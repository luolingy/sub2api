package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// --- model_alias -----------------------------------------------------------

// modelAliasModule rewrites the top-level JSON "model" field of gateway API
// requests according to a configured alias table.
type modelAliasModule struct {
	rules map[string]string
}

func newModelAliasModule(rules map[string]string) *modelAliasModule {
	copied := make(map[string]string, len(rules))
	for from, to := range rules {
		from = strings.TrimSpace(from)
		to = strings.TrimSpace(to)
		if from != "" && to != "" && from != to {
			copied[from] = to
		}
	}
	return &modelAliasModule{rules: copied}
}

func (m *modelAliasModule) Name() string { return "model_alias" }

func (m *modelAliasModule) Match(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return false
	}
	switch r.URL.Path {
	case "/v1/messages", "/v1/chat/completions", "/v1/responses":
		return true
	}
	return strings.HasPrefix(r.URL.Path, "/v1/responses/")
}

func (m *modelAliasModule) Rewrite(body []byte) ([]byte, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return body, nil
	}
	// Conflicting duplicate "model" keys are rejected by Sub2API itself; leave
	// those bodies byte-for-byte untouched so that protection still applies.
	if hasDuplicateTopLevelKey(body, "model") {
		return body, nil
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(body, &payload); err != nil {
		return body, nil
	}
	raw, ok := payload["model"]
	if !ok {
		return body, nil
	}
	var model string
	if err := json.Unmarshal(raw, &model); err != nil {
		return body, nil
	}
	alias, ok := m.rules[model]
	if !ok || alias == model {
		return body, nil
	}
	encoded, err := json.Marshal(alias)
	if err != nil {
		return nil, err
	}
	payload["model"] = encoded
	return json.Marshal(payload)
}

// hasDuplicateTopLevelKey reports whether the JSON object repeats key name.
func hasDuplicateTopLevelKey(body []byte, name string) bool {
	dec := json.NewDecoder(bytes.NewReader(body))
	tok, err := dec.Token()
	if err != nil {
		return false
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return false
	}
	count := 0
	for dec.More() {
		keyToken, err := dec.Token()
		if err != nil {
			return false
		}
		key, _ := keyToken.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return false
		}
		if key == name {
			count++
			if count > 1 {
				return true
			}
		}
	}
	return false
}

// --- response_stamp --------------------------------------------------------

type responseStampModule struct {
	value string
}

func (m *responseStampModule) Name() string { return "response_stamp" }

func (m *responseStampModule) OnResponse(res *http.Response) {
	res.Header.Set("X-Gateway", m.value)
}

// --- info_endpoint ---------------------------------------------------------

// infoModule serves gateway-owned endpoints for health checks and module
// introspection. These paths never reach Sub2API.
type infoModule struct {
	gw *Gateway
}

func (m *infoModule) Name() string { return "info_endpoint" }

func (m *infoModule) Handle(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/_gateway/healthz":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			methodNotAllowed(w)
			return true
		}
		encodeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return true
	case "/_gateway/info":
		if r.Method != http.MethodGet {
			methodNotAllowed(w)
			return true
		}
		encodeJSON(w, http.StatusOK, map[string]any{
			"name":               "sub2api-gateway",
			"version":            gatewayVersion,
			"modules":            m.gw.ModuleNames(),
			"rewritten_requests": m.gw.rewrittenRequests.Load(),
			"upstream_errors":    m.gw.upstreamErrors.Load(),
			"uptime_seconds":     int(time.Since(m.gw.started).Seconds()),
		})
		return true
	}
	return false
}

// --- rate_limit ------------------------------------------------------------

// rateLimitModule is a fixed-window-per-minute limiter keyed by API key or
// client IP. It runs before any body is read, so a flood never reaches the
// upstream or allocates buffers. Entries older than two minutes are evicted
// opportunistically to keep memory bounded.
type rateLimitModule struct {
	cfg     RateLimitConfig
	mu      sync.Mutex
	buckets map[string]*rateBucket
	lastGC  time.Time
}

type rateBucket struct {
	minute int64
	count  int
}

func newRateLimitModule(cfg RateLimitConfig) *rateLimitModule {
	return &rateLimitModule{cfg: cfg, buckets: make(map[string]*rateBucket), lastGC: time.Now()}
}

func (m *rateLimitModule) Name() string { return "rate_limit" }

func (m *rateLimitModule) Guard(w http.ResponseWriter, r *http.Request) bool {
	if len(m.cfg.Paths) > 0 && !containsString(m.cfg.Paths, r.URL.Path) {
		return false
	}
	key := m.clientKey(r)
	minute := time.Now().Unix() / 60

	m.mu.Lock()
	if minute != m.lastGC.Unix()/60 {
		for k, b := range m.buckets {
			if b.minute < minute-1 {
				delete(m.buckets, k)
			}
		}
		m.lastGC = time.Now()
	}
	b := m.buckets[key]
	if b == nil || b.minute != minute {
		b = &rateBucket{minute: minute}
		m.buckets[key] = b
	}
	b.count++
	exceeded := b.count > m.cfg.Burst
	m.mu.Unlock()

	if exceeded {
		w.Header().Set("Retry-After", "60")
		writeJSONError(w, http.StatusTooManyRequests, "rate_limited",
			fmt.Sprintf("gateway rate limit exceeded: %d requests/minute", m.cfg.RequestsPerMinute))
		return true
	}
	return false
}

func (m *rateLimitModule) clientKey(r *http.Request) string {
	if m.cfg.KeyBy == "api_key" {
		if v := r.Header.Get("x-api-key"); v != "" {
			return "key:" + v
		}
		if v := r.Header.Get("Authorization"); strings.HasPrefix(v, "Bearer ") {
			return "key:" + strings.TrimPrefix(v, "Bearer ")
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return "ip:" + host
}

// --- access_log ------------------------------------------------------------

// statusCaptureWriter records the final status code without buffering the body,
// so SSE and WebSocket upgrades keep streaming normally.
type statusCaptureWriter struct {
	http.ResponseWriter
	status   int
	hijacked bool
}

func (w *statusCaptureWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusCaptureWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

func (w *statusCaptureWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusCaptureWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("gateway: underlying writer does not support Hijack")
	}
	w.hijacked = true
	return h.Hijack()
}

func (w *statusCaptureWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

type accessLogModule struct {
	includeAuthKey bool
}

func (m *accessLogModule) Name() string { return "access_log" }

func (m *accessLogModule) Wrap(w http.ResponseWriter) http.ResponseWriter {
	return &statusCaptureWriter{ResponseWriter: w}
}

func (m *accessLogModule) OnFinish(w http.ResponseWriter, r *http.Request, d time.Duration) {
	status := 0
	hijacked := false
	if sw, ok := w.(*statusCaptureWriter); ok {
		status = sw.status
		hijacked = sw.hijacked
	}
	if status == 0 {
		status = 200 // hijacked (WebSocket) or no explicit WriteHeader
	}
	clientIP, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		clientIP = r.RemoteAddr
	}
	authKey := "-"
	if m.includeAuthKey {
		if v := r.Header.Get("x-api-key"); v != "" {
			authKey = redactKey(v)
		} else if v := r.Header.Get("Authorization"); strings.HasPrefix(v, "Bearer ") {
			authKey = redactKey(strings.TrimPrefix(v, "Bearer "))
		}
	}
	ws := ""
	if hijacked {
		ws = " ws=upgrade"
	}
	log.Printf("access method=%s path=%s status=%d duration=%s ip=%s key=%s%s",
		r.Method, r.URL.Path, status, d.Round(time.Millisecond), clientIP, authKey, ws)
}

func redactKey(v string) string {
	if len(v) <= 8 {
		return "***"
	}
	return v[:4] + "…" + v[len(v)-4:]
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
