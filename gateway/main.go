// FileVault API Gateway
// Authors: dyelubay, bsandykb
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dyelubay/filevault/gateway/internal/handler"
	"github.com/dyelubay/filevault/pkg/config"
	"github.com/dyelubay/filevault/pkg/logger"
)

func main() {
	cfg := config.Load()
	log := logger.New(cfg.LogLevel)
	log.Info("starting gateway", slog.String("authors", "dyelubay, bsandykb"))

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	h, err := handler.New(cfg, log)
	if err != nil {
		log.Error("init handler failed", slog.Any("error", err))
		os.Exit(1)
	}

	server := &http.Server{
		Addr:              cfg.GatewayAddr,
		Handler:           h.Router(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	log.Info("gateway listening", slog.String("addr", cfg.GatewayAddr))
	var serveErr error
	if cfg.TLSEnabled {
		serveErr = server.ListenAndServeTLS(cfg.TLSCertFile, cfg.TLSKeyFile)
	} else {
		serveErr = server.ListenAndServe()
	}
	if serveErr != nil && serveErr != http.ErrServerClosed {
		log.Error("serve failed", slog.Any("error", serveErr))
		os.Exit(1)
	}
}
