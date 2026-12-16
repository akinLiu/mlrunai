// Command server runs the admin-api HTTP service.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"mlrunai/admin-api/internal/config"
	"mlrunai/admin-api/internal/db"
	"mlrunai/admin-api/internal/httpapi"
	"mlrunai/admin-api/internal/internalclient"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("admin-api: configuration error: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("admin-api: database connection failed: %v", err)
	}
	defer pool.Close()

	server := httpapi.NewServer(cfg, pool, internalclient.New(cfg.UserAPIInternalURL, cfg.InternalAPIToken))
	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           server.Router(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("admin-api listening on :%s (env=%s, user-api=%s)", cfg.Port, cfg.AppEnv, cfg.UserAPIInternalURL)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatalf("admin-api: server error: %v", err)
		}
	case <-ctx.Done():
		log.Printf("admin-api: shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			log.Printf("admin-api: graceful shutdown failed: %v", err)
		}
	}
}
