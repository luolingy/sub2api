package main

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOfflineImageTaskRunsOnServerPersistsImageAndScopesByKey(t *testing.T) {
	image := []byte("fake-png-data")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Errorf("unexpected authorization: %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString(image)}}})
	}))
	defer upstream.Close()

	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	storage := t.TempDir()
	cfg := &Config{OfflineImageTasks: OfflineImageTasksConfig{Enabled: true, StorageDir: storage, RetentionDays: 7, Workers: 1, RequestTimeoutSeconds: 60}}
	gw, err := NewGateway(cfg, upstreamURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if m, ok := findOfflineImageTasks(gw); ok {
			m.cancel()
		}
	}()
	server := httptest.NewServer(gw)
	defer server.Close()

	req, _ := http.NewRequest(http.MethodPost, server.URL+"/_gateway/image-tasks", strings.NewReader(`{"model":"gpt-image-1","prompt":"draw a cat","n":1}`))
	req.Header.Set("Authorization", "Bearer sk-test")
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var submitted offlineImageTask
	if err := json.NewDecoder(res.Body).Decode(&submitted); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusAccepted || submitted.ID == "" {
		t.Fatalf("submit status=%d task=%+v", res.StatusCode, submitted)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		poll, _ := http.NewRequest(http.MethodGet, server.URL+"/_gateway/image-tasks/"+submitted.ID, nil)
		poll.Header.Set("Authorization", "Bearer sk-test")
		pollRes, err := http.DefaultClient.Do(poll)
		if err != nil {
			t.Fatal(err)
		}
		var current offlineImageTask
		_ = json.NewDecoder(pollRes.Body).Decode(&current)
		pollRes.Body.Close()
		if current.Status == "completed" {
			if !current.ExpiresAt.After(time.Now().Add(6 * 24 * time.Hour)) {
				t.Fatalf("expiry is not seven days: %s", current.ExpiresAt)
			}
			if len(current.Images) != 1 {
				t.Fatalf("images=%v", current.Images)
			}
			if _, err := os.Stat(filepath.Join(storage, submitted.ID, "image-01.png")); err != nil {
				t.Fatalf("image was not persisted: %v", err)
			}
			imageReq, _ := http.NewRequest(http.MethodGet, server.URL+"/_gateway/image-tasks/"+submitted.ID+"/images/0", nil)
			imageReq.Header.Set("Authorization", "Bearer sk-test")
			imageRes, err := http.DefaultClient.Do(imageReq)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := io.ReadAll(imageRes.Body)
			imageRes.Body.Close()
			if string(got) != string(image) {
				t.Fatalf("stored image=%q", got)
			}
			wrongKey, _ := http.NewRequest(http.MethodGet, server.URL+"/_gateway/image-tasks/"+submitted.ID, nil)
			wrongKey.Header.Set("Authorization", "Bearer other-key")
			wrongRes, err := http.DefaultClient.Do(wrongKey)
			if err != nil {
				t.Fatal(err)
			}
			wrongRes.Body.Close()
			if wrongRes.StatusCode != http.StatusNotFound {
				t.Fatalf("wrong key status=%d, want 404", wrongRes.StatusCode)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("task did not complete before deadline")
}

func TestOfflineImageTaskRejectsPrivateImageHosts(t *testing.T) {
	for _, raw := range []string{"http://127.0.0.1/image.png", "http://localhost/image.png", "file:///etc/passwd", "http://user:pass@example.com/image.png"} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if err := validatePublicImageURL(u); err == nil {
			t.Errorf("validatePublicImageURL(%q) unexpectedly succeeded", raw)
		}
	}
}

func findOfflineImageTasks(g *Gateway) (*offlineImageTasksModule, bool) {
	for _, module := range g.modules {
		if tasks, ok := module.(*offlineImageTasksModule); ok {
			return tasks, true
		}
	}
	return nil, false
}
