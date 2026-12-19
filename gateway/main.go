package main

import (
	"errors"
	"flag"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func main() {
	configPath := flag.String("config", "config.json", "path to the gateway JSON config")
	flag.Parse()

	path := strings.TrimSpace(*configPath)
	if env := strings.TrimSpace(os.Getenv("GATEWAY_CONFIG")); env != "" {
		path = env
	}
	cfg, err := loadConfig(path)
	if err != nil {
		log.Fatalf("gateway: %v", err)
	}

	upstream, err := url.Parse(cfg.Upstream)
	if err != nil || upstream.Host == "" || (upstream.Scheme != "http" && upstream.Scheme != "https") {
		log.Fatalf("gateway: invalid upstream %q (want http:// or https:// URL)", cfg.Upstream)
	}
	gw, err := NewGateway(cfg, upstream)
	if err != nil {
		log.Fatalf("gateway: %v", err)
	}

	server := &http.Server{
		Addr:              cfg.Listen,
		Handler:           gw,
		ReadHeaderTimeout: 30 * time.Second,
		IdleTimeout:       120 * time.Second,
		// No ReadTimeout / WriteTimeout: long uploads and model streams are
		// legitimate traffic; cancellation still propagates through contexts.
	}
	log.Printf("sub2api-gateway %s listening on %s -> %s (modules: %s)",
		gatewayVersion, cfg.Listen, cfg.Upstream, strings.Join(gw.ModuleNames(), ", "))
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("gateway: %v", err)
	}
}
