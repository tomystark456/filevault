// Package config loads environment configuration for FileVault services.
// Authors: dyelubay, bsandykb
package config

import (
	"os"
	"strconv"
)

type Config struct {
	DatabaseURL          string
	JWTSecret            string
	GatewayInternalToken string
	AuthServiceAddr      string
	FileServiceAddr      string
	VersionServiceAddr   string
	TeamServiceAddr      string
	ConflictServiceAddr  string
	AuditServiceAddr     string
	GatewayAddr          string
	TLSEnabled           bool
	TLSCertFile          string
	TLSKeyFile           string
	LogLevel             string
	GRPCPort             string
	ReflectionEnabled    bool
}

func Load() *Config {
	return &Config{
		DatabaseURL:          getEnv("DATABASE_URL", "postgres://filevault:filevault@localhost:5432/filevault?sslmode=disable"),
		JWTSecret:            getEnv("JWT_SECRET", "dev-secret-change-in-production"),
		GatewayInternalToken: getEnv("GATEWAY_INTERNAL_TOKEN", "filevault-gateway-internal"),
		AuthServiceAddr:      getEnv("AUTH_SERVICE_ADDR", "localhost:50051"),
		FileServiceAddr:      getEnv("FILE_SERVICE_ADDR", "localhost:50052"),
		VersionServiceAddr:   getEnv("VERSION_SERVICE_ADDR", "localhost:50053"),
		TeamServiceAddr:      getEnv("TEAM_SERVICE_ADDR", "localhost:50054"),
		ConflictServiceAddr:  getEnv("CONFLICT_SERVICE_ADDR", "localhost:50055"),
		AuditServiceAddr:     getEnv("AUDIT_SERVICE_ADDR", "localhost:50056"),
		GatewayAddr:          getEnv("GATEWAY_ADDR", ":8080"),
		TLSEnabled:           getEnvBool("FILEVAULT_TLS", false),
		TLSCertFile:          getEnv("TLS_CERT_FILE", "deployments/certs/server.crt"),
		TLSKeyFile:           getEnv("TLS_KEY_FILE", "deployments/certs/server.key"),
		LogLevel:             getEnv("LOG_LEVEL", "info"),
		GRPCPort:             getEnv("GRPC_PORT", "50051"),
		ReflectionEnabled:    getEnvBool("GRPC_REFLECTION", false),
	}
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}
