package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func newTestGateway(t *testing.T, upstream string, cfg Config) *httptest.Server {
	t.Helper()
	u, err := url.Parse(upstream)
	if err != nil {
		t.Fatalf("parse upstream: %v", err)
	}
	cfg.Upstream = upstream
	cfg.normalize()
	gw, err := NewGateway(&cfg, u)
	if err != nil {
		t.Fatalf("NewGateway: %v", err)
	}
	srv := httptest.NewServer(gw)
	t.Cleanup(srv.Close)
	return srv
}

func TestGatewayProxiesPathQueryAndAuth(t *testing.T) {
	var gotPath, gotQuery, gotAuth, gotForwardedFor string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotAuth = r.Header.Get("Authorization")
		gotForwardedFor = r.Header.Get("X-Forwarded-For")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"m1"}]}`)
	}))
	defer upstream.Close()

	gw := newTestGateway(t, upstream.URL, Config{ResponseStamp: ResponseStampConfig{Enabled: true}})

	req, err := http.NewRequest(http.MethodGet, gw.URL+"/v1/models?format=codex&x=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer sk-test")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET via gateway: %v", err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)

	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	if string(body) != `{"data":[{"id":"m1"}]}` {
		t.Fatalf("body = %q", body)
	}
	if gotPath != "/v1/models" || gotQuery != "format=codex&x=1" {
		t.Fatalf("upstream saw path=%q query=%q", gotPath, gotQuery)
	}
	if gotAuth != "Bearer sk-test" {
		t.Fatalf("Authorization was not forwarded: %q", gotAuth)
	}
	if gotForwardedFor == "" {
		t.Fatal("X-Forwarded-For was not set for the upstream")
	}
	if got := res.Header.Get("X-Gateway"); got != "sub2api-gateway/"+gatewayVersion {
		t.Fatalf("X-Gateway = %q", got)
	}
}

func TestModelAliasRewritesJSONBody(t *testing.T) {
	var gotBody []byte
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer upstream.Close()

	gw := newTestGateway(t, upstream.URL, Config{
		ModelAlias: ModelAliasConfig{
			Enabled: true,
			Rules:   map[string]string{"gpt-5-mini": "claude-haiku-4-5"},
		},
	})

	res, err := http.Post(gw.URL+"/v1/messages", "application/json",
		strings.NewReader(`{"model":"gpt-5-mini","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatalf("POST via gateway: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}

	var received map[string]any
	if err := json.Unmarshal(gotBody, &received); err != nil {
		t.Fatalf("upstream body is not JSON: %v (%q)", err, gotBody)
	}
	if received["model"] != "claude-haiku-4-5" {
		t.Fatalf("model = %v, want claude-haiku-4-5", received["model"])
	}
	if received["stream"] != true {
		t.Fatalf("stream flag was lost: %v", received["stream"])
	}
}

func TestModelAliasLeavesUnknownModelAndDuplicatesUntouched(t *testing.T) {
	var gotBody []byte
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer upstream.Close()

	gw := newTestGateway(t, upstream.URL, Config{
		ModelAlias: ModelAliasConfig{
			Enabled: true,
			Rules:   map[string]string{"gpt-5-mini": "claude-haiku-4-5"},
		},
	})

	original := `{"model":"gpt-5-mini","model":"claude-sonnet-4-5"}`
	res, err := http.Post(gw.URL+"/v1/messages", "application/json", strings.NewReader(original))
	if err != nil {
		t.Fatalf("POST via gateway: %v", err)
	}
	res.Body.Close()
	if string(gotBody) != original {
		t.Fatalf("conflicting duplicate model keys must pass through untouched, got %q", gotBody)
	}

	other := `{"model":"some-other-model","input":"x"}`
	res2, err := http.Post(gw.URL+"/v1/responses", "application/json", strings.NewReader(other))
	if err != nil {
		t.Fatalf("POST via gateway: %v", err)
	}
	res2.Body.Close()
	if string(gotBody) != other {
		t.Fatalf("unmatched model must pass through untouched, got %q", gotBody)
	}
}

func TestModelAliasRejectsOversizedBody(t *testing.T) {
	var hits atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	gw := newTestGateway(t, upstream.URL, Config{
		MaxRewriteBodyBytes: 32,
		ModelAlias: ModelAliasConfig{
			Enabled: true,
			Rules:   map[string]string{"a": "b"},
		},
	})

	big := `{"model":"a","messages":[{"role":"user","content":"` + strings.Repeat("x", 64) + `"}]}`
	res, err := http.Post(gw.URL+"/v1/messages", "application/json", strings.NewReader(big))
	if err != nil {
		t.Fatalf("POST via gateway: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", res.StatusCode)
	}
	if hits.Load() != 0 {
		t.Fatal("oversized rewritten body must not reach upstream")
	}
}

func TestGatewayStreamsSSEWithoutBuffering(t *testing.T) {
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("upstream response writer is not flushable")
			return
		}
		_, _ = io.WriteString(w, "data: first\n\n")
		flusher.Flush()
		<-release
		_, _ = io.WriteString(w, "data: second\n\n")
		flusher.Flush()
	}))
	defer upstream.Close()

	gw := newTestGateway(t, upstream.URL, Config{
		ModelAlias: ModelAliasConfig{
			Enabled: true,
			Rules:   map[string]string{"a": "b"},
		},
	})

	req, err := http.NewRequest(http.MethodPost, gw.URL+"/v1/messages", strings.NewReader(`{"model":"a","stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST via gateway: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}

	reader := bufio.NewReader(res.Body)
	type lineResult struct {
		line string
		err  error
	}
	first := make(chan lineResult, 1)
	go func() {
		line, err := reader.ReadString('\n')
		first <- lineResult{line: line, err: err}
	}()

	select {
	case got := <-first:
		if got.err != nil {
			t.Fatalf("read first SSE line: %v", got.err)
		}
		if strings.TrimSpace(got.line) != "data: first" {
			t.Fatalf("first SSE line = %q", got.line)
		}
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("first SSE event was buffered by the gateway")
	}
	close(release)

	rest, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read rest: %v", err)
	}
	if !strings.Contains(string(rest), "data: second") {
		t.Fatalf("second SSE event missing: %q", rest)
	}
}

func TestInfoEndpointServedByGateway(t *testing.T) {
	var hits atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	}))
	defer upstream.Close()

	gw := newTestGateway(t, upstream.URL, Config{
		InfoEndpoint:  InfoEndpointConfig{Enabled: true},
		ResponseStamp: ResponseStampConfig{Enabled: true},
	})

	res, err := http.Get(gw.URL + "/_gateway/info")
	if err != nil {
		t.Fatalf("GET info: %v", err)
	}
	var info struct {
		Name    string   `json:"name"`
		Modules []string `json:"modules"`
	}
	if err := json.NewDecoder(res.Body).Decode(&info); err != nil {
		t.Fatalf("decode info: %v", err)
	}
	res.Body.Close()
	if info.Name != "sub2api-gateway" || !containsString(info.Modules, "info_endpoint") {
		t.Fatalf("unexpected info payload: %+v", info)
	}
	if hits.Load() != 0 {
		t.Fatal("gateway-owned endpoint must not reach upstream")
	}

	health, err := http.Get(gw.URL + "/_gateway/healthz")
	if err != nil {
		t.Fatalf("GET healthz: %v", err)
	}
	health.Body.Close()
	if health.StatusCode != http.StatusOK {
		t.Fatalf("healthz status = %d", health.StatusCode)
	}

	proxied, err := http.Get(gw.URL + "/health")
	if err != nil {
		t.Fatalf("GET /health through gateway: %v", err)
	}
	proxied.Body.Close()
	if hits.Load() != 1 {
		t.Fatalf("upstream hits = %d, want 1 (transparent passthrough)", hits.Load())
	}
}

func TestGatewayProxiesWebSocketUpgrade(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")
		msgType, data, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		_ = conn.Write(r.Context(), msgType, append([]byte("echo:"), data...))
	}))
	defer upstream.Close()

	gw := newTestGateway(t, upstream.URL, Config{})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(gw.URL, "http") + "/v1/realtime?model=a"
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial via gateway: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	if err := conn.Write(ctx, websocket.MessageText, []byte("ping")); err != nil {
		t.Fatalf("write: %v", err)
	}
	msgType, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if msgType != websocket.MessageText || string(data) != "echo:ping" {
		t.Fatalf("got %v %q", msgType, data)
	}
}

func TestRateLimitRejectsExcessRequests(t *testing.T) {
	var hits atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer upstream.Close()

	gw := newTestGateway(t, upstream.URL, Config{
		RateLimit: RateLimitConfig{Enabled: true, RequestsPerMinute: 100, Burst: 2, KeyBy: "ip"},
	})

	for i := 0; i < 2; i++ {
		res, err := http.Get(gw.URL + "/health")
		if err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("request %d status = %d, want 200", i, res.StatusCode)
		}
	}
	res, err := http.Get(gw.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("third request status = %d, want 429", res.StatusCode)
	}
	if got := res.Header.Get("Retry-After"); got != "60" {
		t.Fatalf("Retry-After = %q, want 60", got)
	}
	if hits.Load() != 2 {
		t.Fatalf("upstream hits = %d, want 2 (third must be blocked)", hits.Load())
	}
}

func TestRateLimitScopesByAPIKey(t *testing.T) {
	var hits atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer upstream.Close()

	gw := newTestGateway(t, upstream.URL, Config{
		RateLimit: RateLimitConfig{Enabled: true, RequestsPerMinute: 100, Burst: 1, KeyBy: "api_key"},
	})

	do := func(key string) int {
		req, _ := http.NewRequest(http.MethodGet, gw.URL+"/v1/models", nil)
		req.Header.Set("x-api-key", key)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("request with %s: %v", key, err)
		}
		res.Body.Close()
		return res.StatusCode
	}

	if got := do("sk-alice"); got != http.StatusOK {
		t.Fatalf("alice first = %d, want 200", got)
	}
	if got := do("sk-alice"); got != http.StatusTooManyRequests {
		t.Fatalf("alice second = %d, want 429", got)
	}
	if got := do("sk-bob"); got != http.StatusOK {
		t.Fatalf("bob first = %d, want 200 (independent bucket)", got)
	}
	if hits.Load() != 2 {
		t.Fatalf("upstream hits = %d, want 2", hits.Load())
	}
}

func TestRateLimitPathFilter(t *testing.T) {
	var hits atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer upstream.Close()

	gw := newTestGateway(t, upstream.URL, Config{
		RateLimit: RateLimitConfig{
			Enabled: true, RequestsPerMinute: 100, Burst: 1, KeyBy: "ip",
			Paths: []string{"/v1/messages"},
		},
	})

	// /health is not in Paths: unlimited.
	for i := 0; i < 3; i++ {
		res, err := http.Get(gw.URL + "/health")
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("unfiltered request %d = %d, want 200", i, res.StatusCode)
		}
	}
	// /v1/messages is limited.
	req, _ := http.NewRequest(http.MethodPost, gw.URL+"/v1/messages", strings.NewReader(`{"model":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("first /v1/messages = %d, want 200", res.StatusCode)
	}
	req2, _ := http.NewRequest(http.MethodPost, gw.URL+"/v1/messages", strings.NewReader(`{"model":"x"}`))
	req2.Header.Set("Content-Type", "application/json")
	res2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	res2.Body.Close()
	if res2.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second /v1/messages = %d, want 429", res2.StatusCode)
	}
	if hits.Load() != 4 {
		t.Fatalf("upstream hits = %d, want 4 (3 health + 1 messages)", hits.Load())
	}
}

func TestAccessLogCapturesStatus(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer upstream.Close()

	// Just ensure enabling access_log does not break proxying and the wrapper
	// still forwards the real status code.
	gw := newTestGateway(t, upstream.URL, Config{
		AccessLog: AccessLogConfig{Enabled: true, IncludeAuthKey: true},
	})
	res, err := http.Get(gw.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (wrapper must not swallow it)", res.StatusCode)
	}
}
