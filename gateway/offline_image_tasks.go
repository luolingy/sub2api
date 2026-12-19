package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxOfflineImageRequestBytes = 32 << 20
const maxOfflineImageStorageBytes = int64(5 << 30)

type offlineImageTask struct {
	ID          string    `json:"id"`
	Owner       string    `json:"owner"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	Model       string    `json:"model"`
	Prompt      string    `json:"prompt"`
	Count       int       `json:"count"`
	Error       string    `json:"error,omitempty"`
	Images      []string  `json:"images,omitempty"`
	ContentType string    `json:"content_type,omitempty"`
	// Authorization is intentionally process-memory-only, never persisted.
	apiKey string `json:"-"`
	body   []byte `json:"-"`
}

type offlineImageTasksModule struct {
	cfg      OfflineImageTasksConfig
	upstream *url.URL
	client   *http.Client
	mu       sync.RWMutex
	tasks    map[string]*offlineImageTask
	queue    chan string
	rootCtx  context.Context
	cancel   context.CancelFunc
}

func newOfflineImageTasksModule(cfg OfflineImageTasksConfig, upstream *url.URL) (*offlineImageTasksModule, error) {
	root, cancel := context.WithCancel(context.Background())
	m := &offlineImageTasksModule{cfg: cfg, upstream: upstream, client: &http.Client{Timeout: time.Duration(cfg.RequestTimeoutSeconds) * time.Second}, tasks: make(map[string]*offlineImageTask), queue: make(chan string, cfg.Workers*8), rootCtx: root, cancel: cancel}
	if err := m.load(); err != nil {
		cancel()
		return nil, err
	}
	m.cleanupExpired()
	for i := 0; i < cfg.Workers; i++ {
		go m.worker()
	}
	go m.cleanupLoop()
	return m, nil
}

func (m *offlineImageTasksModule) Name() string { return "offline_image_tasks" }

func (m *offlineImageTasksModule) Handle(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path == "/_gateway/image-tasks" {
		switch r.Method {
		case http.MethodPost:
			m.submit(w, r)
		case http.MethodGet:
			m.list(w, r)
		default:
			w.Header().Set("Allow", "GET, POST")
			writeJSONError(w, 405, "method_not_allowed", "method not allowed")
		}
		return true
	}
	if strings.HasPrefix(r.URL.Path, "/_gateway/image-tasks/") {
		m.serveTaskPath(w, r)
		return true
	}
	return false
}

func (m *offlineImageTasksModule) submit(w http.ResponseWriter, r *http.Request) {
	key := requestAPIKey(r)
	if key == "" {
		writeJSONError(w, 401, "authentication_error", "a bearer API key is required")
		return
	}
	if r.ContentLength > maxOfflineImageRequestBytes {
		writeJSONError(w, 413, "request_too_large", "image task request exceeds 32 MiB")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxOfflineImageRequestBytes+1))
	if err != nil || len(body) > maxOfflineImageRequestBytes {
		writeJSONError(w, 413, "request_too_large", "image task request exceeds 32 MiB")
		return
	}
	model, prompt, count, err := inspectImageRequest(r.Header.Get("Content-Type"), body)
	if err != nil {
		writeJSONError(w, 400, "invalid_request", err.Error())
		return
	}
	id, err := randomTaskID()
	if err != nil {
		writeJSONError(w, 500, "internal_error", "could not allocate image task id")
		return
	}
	now := time.Now().UTC()
	task := &offlineImageTask{ID: id, Owner: ownerHash(key), Status: "queued", CreatedAt: now, ExpiresAt: now.Add(time.Duration(m.cfg.RetentionDays) * 24 * time.Hour), Model: model, Prompt: prompt, Count: count, ContentType: r.Header.Get("Content-Type"), apiKey: key, body: body}
	m.mu.Lock()
	quota := m.cfg.StorageQuotaBytes
	if quota <= 0 {
		quota = maxOfflineImageStorageBytes
	}
	if m.storageBytes() > quota-int64(len(body)) {
		m.mu.Unlock()
		writeJSONError(w, 507, "storage_full", "offline image task storage is full; wait for expired files to be removed")
		return
	}
	m.tasks[id] = task
	accepted := m.publicTask(task)
	err = m.persist(task)
	m.mu.Unlock()
	if err != nil {
		m.mu.Lock()
		delete(m.tasks, id)
		m.mu.Unlock()
		writeJSONError(w, 500, "storage_error", "could not persist image task")
		return
	}
	select {
	case m.queue <- id:
		encodeJSON(w, http.StatusAccepted, accepted)
	default:
		m.mu.Lock()
		task.Status = "failed"
		task.Error = "image task queue is full"
		_ = m.persist(task)
		m.mu.Unlock()
		writeJSONError(w, 503, "queue_full", "image task queue is full; retry later")
	}
}

func (m *offlineImageTasksModule) list(w http.ResponseWriter, r *http.Request) {
	key := requestAPIKey(r)
	if key == "" {
		writeJSONError(w, 401, "authentication_error", "a bearer API key is required")
		return
	}
	owner := ownerHash(key)
	m.mu.RLock()
	out := make([]map[string]any, 0)
	for _, t := range m.tasks {
		if t.Owner == owner {
			out = append(out, m.publicTask(t))
		}
	}
	m.mu.RUnlock()
	encodeJSON(w, 200, map[string]any{"data": out})
}

func (m *offlineImageTasksModule) serveTaskPath(w http.ResponseWriter, r *http.Request) {
	key := requestAPIKey(r)
	if key == "" {
		writeJSONError(w, 401, "authentication_error", "a bearer API key is required")
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/_gateway/image-tasks/"), "/")
	id := parts[0]
	m.mu.RLock()
	task := m.tasks[id]
	if task != nil {
		copyTask := *task
		task = &copyTask
	}
	m.mu.RUnlock()
	if task == nil || task.Owner != ownerHash(key) {
		writeJSONError(w, 404, "not_found", "image task not found")
		return
	}
	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			methodNotAllowed(w)
			return
		}
		encodeJSON(w, 200, m.publicTask(task))
		return
	}
	if len(parts) == 3 && parts[1] == "images" && r.Method == http.MethodGet {
		index, err := parseImageIndex(parts[2])
		if err != nil || index < 0 || index >= len(task.Images) {
			writeJSONError(w, 404, "not_found", "image not found")
			return
		}
		path := filepath.Join(m.cfg.StorageDir, id, task.Images[index])
		if task.ExpiresAt.Before(time.Now()) {
			writeJSONError(w, 404, "not_found", "image task expired")
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=300")
		http.ServeFile(w, r, path)
		return
	}
	writeJSONError(w, 404, "not_found", "image task route not found")
}

func (m *offlineImageTasksModule) publicTask(t *offlineImageTask) map[string]any {
	out := map[string]any{"id": t.ID, "status": t.Status, "created_at": t.CreatedAt, "expires_at": t.ExpiresAt, "model": t.Model, "prompt": t.Prompt, "count": t.Count}
	if t.Error != "" {
		out["error"] = t.Error
	}
	images := make([]string, 0, len(t.Images))
	for i := range t.Images {
		images = append(images, fmt.Sprintf("/_gateway/image-tasks/%s/images/%d", t.ID, i))
	}
	out["images"] = images
	return out
}

func (m *offlineImageTasksModule) worker() {
	for {
		select {
		case <-m.rootCtx.Done():
			return
		case id := <-m.queue:
			m.runTask(id)
		}
	}
}

func (m *offlineImageTasksModule) runTask(id string) {
	m.mu.Lock()
	task := m.tasks[id]
	if task == nil || task.Status != "queued" {
		m.mu.Unlock()
		return
	}
	task.Status = "running"
	_ = m.persist(task)
	snapshot := *task
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(m.rootCtx, time.Duration(m.cfg.RequestTimeoutSeconds)*time.Second)
	defer cancel()
	path := "/v1/images/generations"
	if strings.Contains(snapshot.ContentType, "multipart/form-data") {
		path = "/v1/images/edits"
	}
	target := *m.upstream
	target.Path = strings.TrimRight(target.Path, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(snapshot.body))
	if err != nil {
		m.fail(id, err)
		return
	}
	req.Header.Set("Authorization", "Bearer "+snapshot.apiKey)
	req.Header.Set("Content-Type", snapshot.ContentType)
	req.Header.Set("Accept", "application/json")
	res, err := m.client.Do(req)
	if err != nil {
		m.fail(id, err)
		return
	}
	defer res.Body.Close()
	response, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		m.fail(id, err)
		return
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var apiErr struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(response, &apiErr)
		if apiErr.Error.Message == "" {
			apiErr.Error.Message = fmt.Sprintf("upstream returned HTTP %d", res.StatusCode)
		}
		m.fail(id, errors.New(apiErr.Error.Message))
		return
	}
	var payload struct {
		Data []struct {
			URL string `json:"url"`
			B64 string `json:"b64_json"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response, &payload); err != nil {
		m.fail(id, errors.New("upstream returned an unsupported image response"))
		return
	}
	dir := filepath.Join(m.cfg.StorageDir, id)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		m.fail(id, err)
		return
	}
	files := make([]string, 0, len(payload.Data))
	for i, item := range payload.Data {
		data := []byte(nil)
		ext := "png"
		if item.B64 != "" {
			data, err = base64.StdEncoding.DecodeString(item.B64)
			if err != nil {
				m.fail(id, errors.New("invalid base64 image from upstream"))
				return
			}
		} else if item.URL != "" {
			data, ext, err = m.fetchImage(ctx, item.URL)
			if err != nil {
				m.fail(id, err)
				return
			}
		} else {
			continue
		}
		quota := m.cfg.StorageQuotaBytes
		if quota <= 0 {
			quota = maxOfflineImageStorageBytes
		}
		if m.storageBytes()+int64(len(data)) > quota {
			m.fail(id, errors.New("offline image task storage quota exceeded"))
			return
		}
		name := fmt.Sprintf("image-%02d.%s", i+1, ext)
		if err = os.WriteFile(filepath.Join(dir, name), data, 0o640); err != nil {
			m.fail(id, err)
			return
		}
		files = append(files, name)
	}
	if len(files) == 0 {
		m.fail(id, errors.New("upstream response did not contain images"))
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if current := m.tasks[id]; current != nil {
		current.Images = files
		current.Status = "completed"
		current.apiKey = ""
		current.body = nil
		_ = m.persist(current)
	}
}

func (m *offlineImageTasksModule) fetchImage(ctx context.Context, raw string) ([]byte, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", errors.New("invalid upstream image URL")
	}
	if err := validatePublicImageURL(u); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, "", err
	}
	fetchClient := &http.Client{
		Timeout: m.client.Timeout,
		Transport: &http.Transport{
			DialContext: safePublicDialContext,
		},
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects while downloading generated image")
			}
			return validatePublicImageURL(next.URL)
		},
	}
	res, err := fetchClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, "", fmt.Errorf("download generated image: HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return nil, "", err
	}
	ext := "png"
	switch strings.ToLower(res.Header.Get("Content-Type")) {
	case "image/jpeg":
		ext = "jpg"
	case "image/webp":
		ext = "webp"
	}
	return data, ext, nil
}

func safePublicDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("could not resolve upstream image host")
	}
	var lastErr error
	for _, ip := range ips {
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			return nil, errors.New("upstream image host resolved to a private address")
		}
		conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func validatePublicImageURL(u *url.URL) error {
	if (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Hostname() == "" {
		return errors.New("upstream image URL must use http or https without embedded credentials")
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "metadata.google.internal" {
		return errors.New("upstream image host is not allowed")
	}
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return errors.New("could not resolve upstream image host")
	}
	for _, ip := range ips {
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			return errors.New("upstream image host resolved to a private address")
		}
	}
	return nil
}

func (m *offlineImageTasksModule) fail(id string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.tasks[id]; t != nil {
		_ = os.RemoveAll(filepath.Join(m.cfg.StorageDir, id))
		t.Status = "failed"
		t.Error = err.Error()
		t.apiKey = ""
		t.body = nil
		_ = m.persist(t)
	}
}
func (m *offlineImageTasksModule) persist(t *offlineImageTask) error {
	if err := os.MkdirAll(m.cfg.StorageDir, 0o750); err != nil {
		return err
	}
	raw, err := json.Marshal(t)
	if err != nil {
		return err
	}
	tmp := filepath.Join(m.cfg.StorageDir, t.ID+".tmp")
	if err = os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(m.cfg.StorageDir, t.ID+".json"))
}
func (m *offlineImageTasksModule) load() error {
	entries, err := os.ReadDir(m.cfg.StorageDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(m.cfg.StorageDir, e.Name()))
		if err != nil {
			continue
		}
		var t offlineImageTask
		if json.Unmarshal(raw, &t) != nil || !validTaskID(t.ID) {
			continue
		}
		validFiles := true
		for _, name := range t.Images {
			if filepath.Base(name) != name || !(strings.HasSuffix(name, ".png") || strings.HasSuffix(name, ".jpg") || strings.HasSuffix(name, ".webp")) {
				validFiles = false
				break
			}
		}
		if !validFiles {
			continue
		}
		if t.Status == "queued" || t.Status == "running" {
			t.Status = "failed"
			t.Error = "gateway restarted before this task completed"
		}
		m.tasks[t.ID] = &t
	}
	return nil
}
func (m *offlineImageTasksModule) cleanupExpired() {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, t := range m.tasks {
		if now.After(t.ExpiresAt) {
			_ = os.RemoveAll(filepath.Join(m.cfg.StorageDir, id))
			_ = os.Remove(filepath.Join(m.cfg.StorageDir, id+".json"))
			delete(m.tasks, id)
		}
	}
}
func (m *offlineImageTasksModule) cleanupLoop() {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-m.rootCtx.Done():
			return
		case <-ticker.C:
			m.cleanupExpired()
		}
	}
}

func (m *offlineImageTasksModule) storageBytes() int64 {
	var total int64
	_ = filepath.Walk(m.cfg.StorageDir, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}
func requestAPIKey(r *http.Request) string {
	v := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(v), "bearer ") {
		return strings.TrimSpace(v[7:])
	}
	return strings.TrimSpace(r.Header.Get("x-api-key"))
}
func ownerHash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}
func randomTaskID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func validTaskID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}
func parseImageIndex(s string) (int, error) {
	var n int
	_, err := fmt.Sscanf(s, "%d", &n)
	if err != nil {
		return 0, err
	}
	return n, nil
}
func inspectImageRequest(contentType string, body []byte) (string, string, int, error) {
	model, prompt, count := "", "", 1
	media, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return model, prompt, count, errors.New("invalid Content-Type")
	}
	if media == "application/json" {
		var v struct {
			Model  string `json:"model"`
			Prompt string `json:"prompt"`
			N      int    `json:"n"`
		}
		if json.Unmarshal(body, &v) != nil {
			return model, prompt, count, errors.New("invalid JSON image request")
		}
		model, prompt = v.Model, v.Prompt
		if v.N > 0 {
			count = v.N
		}
	} else if media == "multipart/form-data" {
		reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
		for {
			part, e := reader.NextPart()
			if e == io.EOF {
				break
			}
			if e != nil {
				return model, prompt, count, errors.New("invalid multipart image request")
			}
			value, _ := io.ReadAll(io.LimitReader(part, 1024))
			switch part.FormName() {
			case "model":
				model = string(value)
			case "prompt":
				prompt = string(value)
			case "n":
				_, _ = fmt.Sscanf(string(value), "%d", &count)
			}
		}
	} else {
		return model, prompt, count, errors.New("only JSON or multipart image requests are supported")
	}
	if strings.TrimSpace(model) == "" || strings.TrimSpace(prompt) == "" {
		return model, prompt, count, errors.New("model and prompt are required")
	}
	if count < 1 || count > 8 {
		return model, prompt, count, errors.New("image count must be between 1 and 8")
	}
	return model, prompt, count, nil
}
