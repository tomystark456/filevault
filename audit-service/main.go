// FileVault Audit and Logging Service
// Authors: dyelubay, bsandykb
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	auditv1 "github.com/dyelubay/filevault/gen/go/audit/v1"
	pkgauth "github.com/dyelubay/filevault/pkg/auth"
	"github.com/dyelubay/filevault/pkg/config"
	"github.com/dyelubay/filevault/pkg/db"
	"github.com/dyelubay/filevault/pkg/grpcutil"
	"github.com/dyelubay/filevault/pkg/logger"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

func main() {
	cfg := config.Load()
	log := logger.New(cfg.LogLevel)
	log.Info("starting audit-service", slog.String("authors", "dyelubay, bsandykb"))

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("database connection failed", slog.Any("error", err))
		os.Exit(1)
	}
	defer pool.Close()

	if err := db.RunMigrations(ctx, pool); err != nil {
		log.Error("migrations failed", slog.Any("error", err))
		os.Exit(1)
	}

	serverOpts, err := grpcutil.NewServerOptions(cfg.TLSEnabled, cfg.TLSCertFile, cfg.TLSKeyFile)
	if err != nil {
		log.Error("tls setup failed", slog.Any("error", err))
		os.Exit(1)
	}
	tm := pkgauth.NewTokenManager(cfg.JWTSecret)
	serverOpts = append(serverOpts, grpc.UnaryInterceptor(grpcutil.UnaryAuditAuthInterceptor(tm, cfg.GatewayInternalToken)))

	grpcServer := grpc.NewServer(serverOpts...)
	auditv1.RegisterAuditServiceServer(grpcServer, NewAuditServer(pool, log))
	if cfg.ReflectionEnabled {
		reflection.Register(grpcServer)
	}

	addr := fmt.Sprintf(":%s", cfg.GRPCPort)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		log.Error("listen failed", slog.Any("error", err))
		os.Exit(1)
	}

	go func() {
		<-ctx.Done()
		grpcServer.GracefulStop()
	}()

	log.Info("audit-service listening", slog.String("addr", addr))
	if err := grpcServer.Serve(listener); err != nil {
		log.Error("serve failed", slog.Any("error", err))
		os.Exit(1)
	}
}
