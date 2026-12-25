package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/imchao9/visor/server/internal/api"
	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/hub"
)

func main() {
	addr := flag.String("addr", ":8090", "HTTP listen address")
	dbPath := flag.String("db", "./data/visor.db", "SQLite database path")
	artifactsDir := flag.String("artifacts", "./data/artifacts", "Directory for screenshots and run artifacts")
	apiKey := flag.String("api-key", os.Getenv("VISOR_API_KEY"), "Global API key required for mobile/MCP clients (recommended on public servers)")
	flag.Parse()

	if *dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(*dbPath), 0o755); err != nil {
			log.Fatalf("failed to create db dir: %v", err)
		}
	}

	store, err := db.Open(*dbPath)
	if err != nil {
		log.Fatalf("failed to open db: %v", err)
	}
	defer store.Close()

	h := hub.New(store, *artifactsDir)
	defer h.Close()

	apiServer := api.NewServerWithAuth(store, h, *artifactsDir, *apiKey)
	if *apiKey != "" {
		log.Printf("API Key authentication ENABLED for app/MCP endpoints")
	} else {
		log.Printf("WARNING: API Key not set (use --api-key or VISOR_API_KEY when exposing publicly)")
	}
	srv := &http.Server{
		Addr:              *addr,
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	go func() {
		log.Printf("灵镜 Visor Server listening on %s (db=%s)", *addr, *dbPath)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}
