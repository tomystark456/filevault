//go:build integration

// Authors: dyelubay, bsandykb
package integration_test

import (
	"context"
	"os"
	"testing"
	"time"

	pkgauth "github.com/dyelubay/filevault/pkg/auth"
	"github.com/dyelubay/filevault/pkg/db"
	"github.com/google/uuid"
)

func setupDB(t *testing.T) *db.PoolWrapper {
	t.Helper()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := db.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect db: %v", err)
	}
	if err := db.RunMigrations(ctx, pool); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	return &db.PoolWrapper{Pool: pool}
}

func TestUploadHistoryRevertFlow(t *testing.T) {
	wrapper := setupDB(t)
	defer wrapper.Pool.Close()

	ctx := context.Background()
	email := uuid.NewString() + "@example.com"
	passwordHash, err := pkgauth.HashPassword("password123")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	userID, fileID, err := wrapper.CreateUserAndUploadFile(ctx, email, "integration-user", passwordHash, "test.txt", []byte("integration content v1"))
	if err != nil {
		t.Fatalf("create user and upload: %v", err)
	}

	versions, err := wrapper.ListVersions(ctx, fileID)
	if err != nil {
		t.Fatalf("list versions: %v", err)
	}
	if len(versions) != 1 {
		t.Fatalf("expected 1 version, got %d", len(versions))
	}

	newVersion, err := wrapper.RevertFile(ctx, fileID, userID, 1)
	if err != nil {
		t.Fatalf("revert file: %v", err)
	}
	if newVersion != 2 {
		t.Fatalf("expected version 2, got %d", newVersion)
	}

	content, err := wrapper.DownloadVersion(ctx, fileID, 2)
	if err != nil {
		t.Fatalf("download version: %v", err)
	}
	if string(content) != "integration content v1" {
		t.Fatalf("unexpected content: %s", string(content))
	}
}
