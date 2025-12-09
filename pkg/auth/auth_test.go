// Authors: dyelubay, bsandykb
package auth_test

import (
	"testing"

	pkgauth "github.com/dyelubay/filevault/pkg/auth"
)

func TestHashPasswordAndCheck(t *testing.T) {
	hash, err := pkgauth.HashPassword("password123")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if err := pkgauth.CheckPassword(hash, "password123"); err != nil {
		t.Fatalf("expected valid password: %v", err)
	}
	if err := pkgauth.CheckPassword(hash, "wrong"); err == nil {
		t.Fatal("expected invalid password error")
	}
}

func TestIssueAndValidateToken(t *testing.T) {
	manager := pkgauth.NewTokenManager("test-secret")
	token, err := manager.IssueToken("user-1", "alice")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	claims, err := manager.ValidateToken(token)
	if err != nil {
		t.Fatalf("validate token: %v", err)
	}
	if claims.UserID != "user-1" || claims.Username != "alice" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
}

func TestHashContentDedup(t *testing.T) {
	content := []byte("hello filevault")
	hash1 := pkgauth.HashContent(content)
	hash2 := pkgauth.HashContent(content)
	if hash1 != hash2 {
		t.Fatalf("expected identical hashes, got %s and %s", hash1, hash2)
	}
	if hash1 == pkgauth.HashContent([]byte("other")) {
		t.Fatal("expected different hash for different content")
	}
}
