// Package grpcutil provides gRPC helpers for FileVault services.
// Authors: dyelubay, bsandykb
package grpcutil

import (
	"context"
	"testing"

	pkgauth "github.com/dyelubay/filevault/pkg/auth"
	"google.golang.org/grpc/metadata"
)

func TestRequireUserMatchesContext(t *testing.T) {
	ctx := WithAuth(context.Background(), "user-1", "alice")

	userID, err := RequireUser(ctx, "user-1")
	if err != nil {
		t.Fatalf("RequireUser: %v", err)
	}
	if userID != "user-1" {
		t.Fatalf("expected user-1, got %s", userID)
	}
}

func TestRequireUserRejectsMismatch(t *testing.T) {
	ctx := WithAuth(context.Background(), "user-1", "alice")

	_, err := RequireUser(ctx, "user-2")
	if err == nil {
		t.Fatal("expected mismatch error")
	}
}

func TestBearerTokenFromMetadata(t *testing.T) {
	tm := pkgauth.NewTokenManager("test-secret")
	token, err := tm.IssueToken("user-1", "alice")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(
		AuthorizationKey, bearerTokenPrefix+token,
	))

	parsed, err := bearerTokenFromContext(ctx)
	if err != nil {
		t.Fatalf("bearerTokenFromContext: %v", err)
	}
	if parsed != token {
		t.Fatalf("token mismatch")
	}
}

func TestInternalTokenFromMetadata(t *testing.T) {
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(InternalTokenKey, "secret"))
	if got := internalTokenFromContext(ctx); got != "secret" {
		t.Fatalf("expected secret, got %q", got)
	}
}
