//go:build integration

// Authors: dyelubay, bsandykb
package integration_test

import (
	"context"
	"testing"

	"github.com/dyelubay/filevault/pkg/db"
	"github.com/google/uuid"
)

func TestPermissionEnforcement(t *testing.T) {
	wrapper := setupDB(t)
	defer wrapper.Pool.Close()

	ctx := context.Background()
	ownerEmail := uuid.NewString() + "@example.com"
	viewerEmail := uuid.NewString() + "@example.com"

	ownerID, fileID, err := wrapper.CreateUserAndUploadFile(ctx, ownerEmail, "owner", "hash", "shared.txt", []byte("shared content"))
	if err != nil {
		t.Fatalf("create owner file: %v", err)
	}

	viewerID, err := wrapper.CreateUser(ctx, viewerEmail, "viewer", "hash")
	if err != nil {
		t.Fatalf("create viewer: %v", err)
	}

	if err := db.CheckFileAccess(ctx, wrapper.Pool, viewerID, fileID, db.PermissionRead); err == nil {
		t.Fatal("viewer should not have access before sharing")
	}

	if err := wrapper.ShareFile(ctx, fileID, ownerID, viewerID, "read"); err != nil {
		t.Fatalf("share file: %v", err)
	}

	if err := db.CheckFileAccess(ctx, wrapper.Pool, viewerID, fileID, db.PermissionRead); err != nil {
		t.Fatalf("viewer should have read access: %v", err)
	}
	if err := db.CheckFileAccess(ctx, wrapper.Pool, viewerID, fileID, db.PermissionEdit); err == nil {
		t.Fatal("viewer should not have edit access")
	}
}

func TestBlobDeduplication(t *testing.T) {
	wrapper := setupDB(t)
	defer wrapper.Pool.Close()

	ctx := context.Background()
	content := []byte("dedup-content")
	emailA := uuid.NewString() + "@example.com"
	emailB := uuid.NewString() + "@example.com"

	_, _, err := wrapper.CreateUserAndUploadFile(ctx, emailA, "user-a", "hash", "a.txt", content)
	if err != nil {
		t.Fatalf("upload a: %v", err)
	}
	_, _, err = wrapper.CreateUserAndUploadFile(ctx, emailB, "user-b", "hash", "b.txt", content)
	if err != nil {
		t.Fatalf("upload b: %v", err)
	}

	var blobCount int
	if err := wrapper.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM blobs`).Scan(&blobCount); err != nil {
		t.Fatalf("count blobs: %v", err)
	}
	if blobCount != 1 {
		t.Fatalf("expected 1 blob after dedup, got %d", blobCount)
	}
}
