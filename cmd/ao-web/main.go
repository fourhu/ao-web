package main

import (
	"log"
	"net/http"
	"os"

	"github.com/fourhu/ao-web/internal/web"
)

func main() {
	cfg, err := web.LoadConfigFromEnv()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	h, err := web.NewServer(cfg)
	if err != nil {
		log.Fatalf("build server: %v", err)
	}

	addr := cfg.ListenAddr
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	if cfg.NoPassword {
		log.Print("WARNING: Web login disabled. Any local process can access this Web server.")
	}
	log.Printf("ao-web listening on http://%s (ao=%s)", addr, cfg.AOBaseURL.String())
	if err := http.ListenAndServe(addr, h); err != nil {
		log.Printf("server stopped: %v", err)
		os.Exit(1)
	}
}
