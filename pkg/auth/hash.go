// Package auth provides JWT and password utilities for FileVault.
// Authors: dyelubay, bsandykb
package auth

import (
	"crypto/sha256"
	"encoding/hex"
)

func HashContent(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}
