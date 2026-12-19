package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	defaultListen              = "127.0.0.1:18082"
	defaultUpstream            = "http://127.0.0.1:8081"
	defaultMaxRewriteBodyBytes = int64(16 << 20)
)

// Config is the gateway's process-level configuration. Each module owns one
// top-level object so adding a module never changes another module's schema.
type Config struct {
	Listen              string                  `json:"listen"`
	Upstream            string                  `json:"upstream"`
	MaxRewriteBodyBytes int64                   `json:"max_rewrite_body_bytes"`
	ModelAlias          ModelAliasConfig        `json:"model_alias"`
	ResponseStamp       ResponseStampConfig     `json:"response_stamp"`
	InfoEndpoint        InfoEndpointConfig      `json:"info_endpoint"`
	RateLimit           RateLimitConfig         `json:"rate_limit"`
	AccessLog           AccessLogConfig         `json:"access_log"`
	OfflineImageTasks   OfflineImageTasksConfig `json:"offline_image_tasks"`
}

type ModelAliasConfig struct {
	Enabled bool              `json:"enabled"`
	Rules   map[string]string `json:"rules"`
}

type ResponseStampConfig struct {
	Enabled bool `json:"enabled"`
}

type InfoEndpointConfig struct {
	Enabled bool `json:"enabled"`
}

type RateLimitConfig struct {
	Enabled           bool     `json:"enabled"`
	RequestsPerMinute int      `json:"requests_per_minute"`
	Burst             int      `json:"burst"`
	KeyBy             string   `json:"key_by"` // "api_key" | "ip"
	Paths             []string `json:"paths"`  // empty = all paths
}

type AccessLogConfig struct {
	Enabled        bool `json:"enabled"`
	IncludeAuthKey bool `json:"include_auth_key"`
}

type OfflineImageTasksConfig struct {
	Enabled               bool   `json:"enabled"`
	StorageDir            string `json:"storage_dir"`
	RetentionDays         int    `json:"retention_days"`
	Workers               int    `json:"workers"`
	RequestTimeoutSeconds int    `json:"request_timeout_seconds"`
	StorageQuotaBytes     int64  `json:"storage_quota_bytes"`
}

func loadConfig(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var cfg Config
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	cfg.normalize()
	// Environment overrides keep the same image usable across compose files.
	if v := strings.TrimSpace(os.Getenv("GATEWAY_LISTEN")); v != "" {
		cfg.Listen = v
	}
	if v := strings.TrimSpace(os.Getenv("GATEWAY_UPSTREAM")); v != "" {
		cfg.Upstream = v
	}
	if v := strings.TrimSpace(os.Getenv("GATEWAY_IMAGE_TASK_STORAGE")); v != "" {
		cfg.OfflineImageTasks.StorageDir = v
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if cfg.RateLimit.Enabled {
		if cfg.RateLimit.RequestsPerMinute <= 0 {
			return nil, errors.New("rate_limit.requests_per_minute must be positive when enabled")
		}
		if cfg.RateLimit.Burst <= 0 {
			cfg.RateLimit.Burst = cfg.RateLimit.RequestsPerMinute
		}
		if cfg.RateLimit.KeyBy == "" {
			cfg.RateLimit.KeyBy = "ip"
		}
		if cfg.RateLimit.KeyBy != "ip" && cfg.RateLimit.KeyBy != "api_key" {
			return nil, errors.New("rate_limit.key_by must be 'ip' or 'api_key'")
		}
	}
	if cfg.OfflineImageTasks.Enabled {
		if cfg.OfflineImageTasks.StorageDir == "" {
			cfg.OfflineImageTasks.StorageDir = "./data/image-tasks"
		}
		if !filepath.IsAbs(cfg.OfflineImageTasks.StorageDir) {
			cfg.OfflineImageTasks.StorageDir = filepath.Clean(cfg.OfflineImageTasks.StorageDir)
		}
		if cfg.OfflineImageTasks.RetentionDays == 0 {
			cfg.OfflineImageTasks.RetentionDays = 7
		}
		if cfg.OfflineImageTasks.RetentionDays < 1 || cfg.OfflineImageTasks.RetentionDays > 30 {
			return nil, errors.New("offline_image_tasks.retention_days must be between 1 and 30")
		}
		if cfg.OfflineImageTasks.Workers == 0 {
			cfg.OfflineImageTasks.Workers = 2
		}
		if cfg.OfflineImageTasks.Workers < 1 || cfg.OfflineImageTasks.Workers > 16 {
			return nil, errors.New("offline_image_tasks.workers must be between 1 and 16")
		}
		if cfg.OfflineImageTasks.RequestTimeoutSeconds == 0 {
			cfg.OfflineImageTasks.RequestTimeoutSeconds = 1800
		}
		if cfg.OfflineImageTasks.RequestTimeoutSeconds < 60 || cfg.OfflineImageTasks.RequestTimeoutSeconds > 7200 {
			return nil, errors.New("offline_image_tasks.request_timeout_seconds must be between 60 and 7200")
		}
		if cfg.OfflineImageTasks.StorageQuotaBytes == 0 {
			cfg.OfflineImageTasks.StorageQuotaBytes = 5 << 30
		}
		if cfg.OfflineImageTasks.StorageQuotaBytes < 1<<20 {
			return nil, errors.New("offline_image_tasks.storage_quota_bytes must be at least 1 MiB")
		}
	}
	return &cfg, nil
}

func (c *Config) normalize() {
	c.Listen = strings.TrimSpace(c.Listen)
	c.Upstream = strings.TrimSpace(c.Upstream)
	if c.Listen == "" {
		c.Listen = defaultListen
	}
	if c.Upstream == "" {
		c.Upstream = defaultUpstream
	}
	if c.MaxRewriteBodyBytes == 0 {
		c.MaxRewriteBodyBytes = defaultMaxRewriteBodyBytes
	}
}

func (c *Config) validate() error {
	if c.MaxRewriteBodyBytes < 0 {
		return errors.New("max_rewrite_body_bytes must be positive")
	}
	return nil
}
