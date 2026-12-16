// Command server runs the user-api HTTP server and background task worker.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"mlrunai/user-api/internal/config"
	"mlrunai/user-api/internal/database"
	"mlrunai/user-api/internal/httpapi"
	"mlrunai/user-api/internal/mailer"
	"mlrunai/user-api/internal/service"
	"mlrunai/user-api/internal/storage"
	"mlrunai/user-api/internal/worker"
)

func main() {
	logger := log.New(os.Stdout, "[user-api] ", log.LstdFlags|log.LUTC)
	cfg := config.Load()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Fatalf("database: %v", err)
	}
	defer pool.Close()

	st, err := storage.New(ctx, storage.Options{
		Driver:      cfg.StorageDriver,
		LocalDir:    cfg.LocalStorageDir,
		S3Endpoint:  cfg.S3Endpoint,
		S3AccessKey: cfg.S3AccessKey,
		S3SecretKey: cfg.S3SecretKey,
		S3Bucket:    cfg.S3Bucket,
		S3UseSSL:    cfg.S3UseSSL,
	})
	if err != nil {
		logger.Fatalf("storage: %v", err)
	}
	mail := mailer.New(cfg.ResendAPIKey, cfg.MailFrom, logger)
	svc := service.New(pool, cfg, st, mail, logger)

	// Bootstrap the initial super_admin account when ADMIN_EMAIL/ADMIN_PASSWORD
	// are configured and no super_admin exists yet.
	bootCtx, cancelBoot := context.WithTimeout(ctx, 30*time.Second)
	if err := svc.BootstrapAdmin(bootCtx); err != nil {
		cancelBoot()
		logger.Fatalf("bootstrap admin: %v", err)
	}
	cancelBoot()

	// Background worker.
	var (
		wg       sync.WaitGroup
		workerOn = cfg.WorkerEnabled && !config.WorkerDisabledByEnv()
	)
	if workerOn {
		wk := worker.New(pool, st, cfg, logger)
		wg.Add(1)
		go func() {
			defer wg.Done()
			wk.Run(ctx, cfg.WorkerPoll)
		}()
	} else {
		logger.Printf("worker: disabled")
	}

	server := &httpapi.Server{Svc: svc}
	httpSrv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           server.Router(),
		ReadHeaderTimeout: 15 * time.Second,
		// No ReadTimeout/WriteTimeout: uploads and downloads can be large and
		// long-lived; handler-level contexts bound upstream calls.
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Printf("listening on :%s (env=%s, worker=%v)", cfg.Port, cfg.AppEnv, workerOn)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		logger.Printf("shutting down")
	case err := <-errCh:
		logger.Printf("http server error: %v", err)
		stop()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		logger.Printf("http shutdown: %v", err)
	}
	wg.Wait()
	if !strings.Contains(strings.ToLower(os.Getenv("APP_ENV")), "production") {
		logger.Printf("stopped")
	}
}
