// Command gateway is a small, module-driven reverse proxy that sits in front of
// Sub2API. It adds features at the HTTP boundary without touching Sub2API
// source code: request rewrites, gateway-owned endpoints and response header
// stamping. Bodies are streamed through untouched unless a module opts in.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"sync/atomic"
	"time"
)

const gatewayVersion = "0.1.0"

// Module is the base interface every feature module implements.
type Module interface {
	Name() string
}

// RequestRewriter lets a module rewrite a request body before it is forwarded
// upstream. Match is called first and must be cheap (no body reads), so large
// uninteresting bodies never get buffered by the gateway.
type RequestRewriter interface {
	Module
	Match(r *http.Request) bool
	Rewrite(body []byte) ([]byte, error)
}

// ResponseObserver may modify upstream response headers. It must not touch the
// response body, so streaming responses stay unbuffered.
type ResponseObserver interface {
	Module
	OnResponse(res *http.Response)
}

// RouteProvider lets a module serve gateway-owned paths. Handle returns true
// once it has written a response.
type RouteProvider interface {
	Module
	Handle(w http.ResponseWriter, r *http.Request) bool
}

// RequestGuard is the earliest hook: it can reject a request before any module
// reads the body or the proxy acquires an upstream connection. Returning true
// means the guard already wrote a response.
type RequestGuard interface {
	Module
	Guard(w http.ResponseWriter, r *http.Request) bool
}

// ResponseWriterWrapper lets a module observe the final status code of a
// proxied response without touching the body (needed by the access logger).
// Wrap returns a wrapper around w; only the wrapper is passed to the proxy.
type ResponseWriterWrapper interface {
	Module
	Wrap(w http.ResponseWriter) http.ResponseWriter
}

// FinishObserver is notified once a proxied request completes, carrying the
// possibly-wrapped writer and the total duration.
type FinishObserver interface {
	Module
	OnFinish(w http.ResponseWriter, r *http.Request, d time.Duration)
}

// Gateway is the http.Handler that wires the enabled modules around a
// transparent reverse proxy to Sub2API.
type Gateway struct {
	cfg      *Config
	upstream *url.URL
	proxy    *httputil.ReverseProxy

	modules   []Module
	rewriters []RequestRewriter
	observers []ResponseObserver
	routes    []RouteProvider
	guards    []RequestGuard
	wrappers  []ResponseWriterWrapper
	finishers []FinishObserver

	started           time.Time
	rewrittenRequests atomic.Int64
	upstreamErrors    atomic.Int64
}

var errBodyTooLarge = errors.New("request body exceeds max_rewrite_body_bytes")

func NewGateway(cfg *Config, upstream *url.URL) (*Gateway, error) {
	if cfg == nil || upstream == nil {
		return nil, errors.New("gateway: nil config or upstream")
	}
	g := &Gateway{cfg: cfg, upstream: upstream, started: time.Now()}

	if cfg.ModelAlias.Enabled && len(cfg.ModelAlias.Rules) > 0 {
		g.addModule(newModelAliasModule(cfg.ModelAlias.Rules))
	}
	if cfg.ResponseStamp.Enabled {
		g.addModule(&responseStampModule{value: "sub2api-gateway/" + gatewayVersion})
	}
	if cfg.InfoEndpoint.Enabled {
		g.addModule(&infoModule{gw: g})
	}
	if cfg.RateLimit.Enabled {
		g.addModule(newRateLimitModule(cfg.RateLimit))
	}
	if cfg.AccessLog.Enabled {
		g.addModule(&accessLogModule{includeAuthKey: cfg.AccessLog.IncludeAuthKey})
	}
	if cfg.OfflineImageTasks.Enabled {
		if err := os.MkdirAll(cfg.OfflineImageTasks.StorageDir, 0o750); err != nil {
			return nil, errors.New("gateway: create offline image task storage: " + err.Error())
		}
		imageTasks, err := newOfflineImageTasksModule(cfg.OfflineImageTasks, upstream)
		if err != nil {
			return nil, err
		}
		g.addModule(imageTasks)
	}

	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          256,
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       120 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		// No ResponseHeaderTimeout: model calls may legitimately take minutes
		// before the first response byte; client cancellation still propagates.
	}
	g.proxy = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(upstream)
			pr.SetXForwarded()
		},
		Transport:     transport,
		FlushInterval: -1,
		ModifyResponse: func(res *http.Response) error {
			for _, ob := range g.observers {
				ob.OnResponse(res)
			}
			return nil
		},
		ErrorHandler: g.handleProxyError,
	}
	return g, nil
}

func (g *Gateway) addModule(m Module) {
	g.modules = append(g.modules, m)
	if rw, ok := m.(RequestRewriter); ok {
		g.rewriters = append(g.rewriters, rw)
	}
	if ob, ok := m.(ResponseObserver); ok {
		g.observers = append(g.observers, ob)
	}
	if rt, ok := m.(RouteProvider); ok {
		g.routes = append(g.routes, rt)
	}
	if gd, ok := m.(RequestGuard); ok {
		g.guards = append(g.guards, gd)
	}
	if ww, ok := m.(ResponseWriterWrapper); ok {
		g.wrappers = append(g.wrappers, ww)
	}
	if fo, ok := m.(FinishObserver); ok {
		g.finishers = append(g.finishers, fo)
	}
}

func (g *Gateway) ModuleNames() []string {
	names := make([]string, 0, len(g.modules))
	for _, m := range g.modules {
		names = append(names, m.Name())
	}
	return names
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	// 1. Gateway-owned endpoints (e.g. /_gateway/info) win over the proxy.
	for _, route := range g.routes {
		if route.Handle(w, r) {
			return
		}
	}

	// 2. Early guards (rate limit etc.) — before any body is read.
	for _, gd := range g.guards {
		if gd.Guard(w, r) {
			return
		}
	}

	// Wrap the writer so observers can capture final status codes.
	for _, ww := range g.wrappers {
		w = ww.Wrap(w)
	}

	// 3. Request-rewriting modules. The body is read only when a module
	// explicitly matched this request; everything else streams straight through.
	if len(g.rewriters) > 0 {
		var matched []RequestRewriter
		for _, rw := range g.rewriters {
			if rw.Match(r) {
				matched = append(matched, rw)
			}
		}
		if len(matched) > 0 {
			body, err := readBodyLimited(r.Body, g.cfg.MaxRewriteBodyBytes)
			if err != nil {
				if errors.Is(err, errBodyTooLarge) {
					writeJSONError(w, http.StatusRequestEntityTooLarge, "request_too_large",
						"request body exceeds the gateway rewrite limit")
				} else {
					writeJSONError(w, http.StatusBadRequest, "invalid_request", "request body could not be read")
				}
				return
			}
			original := body
			for _, rw := range matched {
				body, err = rw.Rewrite(body)
				if err != nil {
					writeJSONError(w, http.StatusBadRequest, "invalid_request", err.Error())
					return
				}
			}
			if !bytes.Equal(original, body) {
				g.rewrittenRequests.Add(1)
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			r.ContentLength = int64(len(body))
			r.TransferEncoding = nil
		}
	}

	// 4. Transparent proxy for everything else (SSE, WebSocket included).
	g.proxy.ServeHTTP(w, r)

	for _, fo := range g.finishers {
		fo.OnFinish(w, r, time.Since(started))
	}
}

func (g *Gateway) handleProxyError(w http.ResponseWriter, r *http.Request, err error) {
	// Client went away: nothing to write, nothing worth logging.
	if r.Context().Err() != nil || errors.Is(err, context.Canceled) {
		return
	}
	g.upstreamErrors.Add(1)
	log.Printf("gateway: upstream request failed: %s %s: %v", r.Method, r.URL.Path, err)
	writeJSONError(w, http.StatusBadGateway, "upstream_unavailable", "Sub2API upstream is unavailable")
}

func readBodyLimited(body io.ReadCloser, max int64) ([]byte, error) {
	if body == nil {
		return nil, nil
	}
	if max <= 0 {
		max = defaultMaxRewriteBodyBytes
	}
	data, err := io.ReadAll(io.LimitReader(body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, errBodyTooLarge
	}
	return data, nil
}

func writeJSONError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"type":    code,
			"message": message,
		},
	})
}

// methodNotAllowed is a shared 405 helper for gateway-owned endpoints.
func methodNotAllowed(w http.ResponseWriter) {
	w.Header().Set("Allow", "GET")
	writeJSONError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
}

func encodeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
