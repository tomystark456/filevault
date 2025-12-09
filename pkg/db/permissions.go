// Package db provides permission helpers for FileVault.
// Authors: dyelubay, bsandykb
package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("forbidden")
	ErrConflict  = errors.New("version conflict")
)

type PermissionLevel string

const (
	PermissionRead  PermissionLevel = "read"
	PermissionEdit  PermissionLevel = "edit"
	PermissionAdmin PermissionLevel = "admin"
)

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func CheckFileAccess(ctx context.Context, pool *pgxpool.Pool, userID, fileID string, required PermissionLevel) error {
	return checkFileAccess(ctx, pool, userID, fileID, required)
}

func CheckFileAccessTx(ctx context.Context, tx pgx.Tx, userID, fileID string, required PermissionLevel) error {
	return checkFileAccess(ctx, tx, userID, fileID, required)
}

func checkFileAccess(ctx context.Context, q querier, userID, fileID string, required PermissionLevel) error {
	var ownerID string
	err := q.QueryRow(ctx, `SELECT owner_id::text FROM files WHERE id = $1`, fileID).Scan(&ownerID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("query file owner: %w", err)
	}

	if ownerID == userID {
		return nil
	}

	var level PermissionLevel
	err = q.QueryRow(ctx, `
		SELECT level FROM permissions WHERE file_id = $1 AND user_id = $2
	`, fileID, userID).Scan(&level)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrForbidden
		}
		return fmt.Errorf("query permission: %w", err)
	}

	if !hasPermission(level, required) {
		return ErrForbidden
	}
	return nil
}

func hasPermission(actual, required PermissionLevel) bool {
	rank := map[PermissionLevel]int{
		PermissionRead:  1,
		PermissionEdit:  2,
		PermissionAdmin: 3,
	}
	return rank[actual] >= rank[required]
}
