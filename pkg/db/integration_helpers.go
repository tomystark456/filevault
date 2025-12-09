// Package db provides test helpers for integration tests.
// Authors: dyelubay, bsandykb
package db

import (
	"context"
	"fmt"

	pkgauth "github.com/dyelubay/filevault/pkg/auth"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PoolWrapper struct {
	Pool *pgxpool.Pool
}

func (p *PoolWrapper) CreateUserAndUploadFile(ctx context.Context, email, username, passwordHash, filename string, content []byte) (userID, fileID string, err error) {
	err = p.Pool.QueryRow(ctx, `
		INSERT INTO users (email, username, password_hash)
		VALUES ($1, $2, $3)
		RETURNING id::text
	`, email, username, passwordHash).Scan(&userID)
	if err != nil {
		return "", "", fmt.Errorf("insert user: %w", err)
	}

	hash := pkgauth.HashContent(content)
	if _, err = p.Pool.Exec(ctx, `
		INSERT INTO blobs (hash, data, size) VALUES ($1, $2, $3)
		ON CONFLICT (hash) DO NOTHING
	`, hash, content, int64(len(content))); err != nil {
		return "", "", fmt.Errorf("insert blob: %w", err)
	}

	err = p.Pool.QueryRow(ctx, `
		INSERT INTO files (name, owner_id, content_type, current_version, latest_hash, size)
		VALUES ($1, $2, 'text/plain', 1, $3, $4)
		RETURNING id::text
	`, filename, userID, hash, int64(len(content))).Scan(&fileID)
	if err != nil {
		return "", "", fmt.Errorf("insert file: %w", err)
	}

	if _, err = p.Pool.Exec(ctx, `
		INSERT INTO file_versions (file_id, version_number, hash, size, author_id, comment)
		VALUES ($1, 1, $2, $3, $4, 'initial')
	`, fileID, hash, int64(len(content)), userID); err != nil {
		return "", "", fmt.Errorf("insert version: %w", err)
	}

	return userID, fileID, nil
}

func (p *PoolWrapper) ListVersions(ctx context.Context, fileID string) ([]int32, error) {
	rows, err := p.Pool.Query(ctx, `SELECT version_number FROM file_versions WHERE file_id = $1 ORDER BY version_number`, fileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var versions []int32
	for rows.Next() {
		var version int32
		if err := rows.Scan(&version); err != nil {
			return nil, err
		}
		versions = append(versions, version)
	}
	return versions, nil
}

func (p *PoolWrapper) RevertFile(ctx context.Context, fileID, userID string, targetVersion int32) (int32, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	var currentVersion int32
	if err := tx.QueryRow(ctx, `SELECT current_version FROM files WHERE id = $1 FOR UPDATE`, fileID).Scan(&currentVersion); err != nil {
		return 0, err
	}

	var hash string
	var size int64
	if err := tx.QueryRow(ctx, `
		SELECT hash, size FROM file_versions WHERE file_id = $1 AND version_number = $2
	`, fileID, targetVersion).Scan(&hash, &size); err != nil {
		return 0, err
	}

	newVersion := currentVersion + 1
	if _, err := tx.Exec(ctx, `
		UPDATE files SET current_version = $1, latest_hash = $2, size = $3, updated_at = NOW() WHERE id = $4
	`, newVersion, hash, size, fileID); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO file_versions (file_id, version_number, hash, size, author_id, comment)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, fileID, newVersion, hash, size, userID, fmt.Sprintf("Reverted to version %d", targetVersion)); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return newVersion, nil
}

func (p *PoolWrapper) DownloadVersion(ctx context.Context, fileID string, version int32) ([]byte, error) {
	var content []byte
	err := p.Pool.QueryRow(ctx, `
		SELECT b.data FROM file_versions fv
		JOIN blobs b ON b.hash = fv.hash
		WHERE fv.file_id = $1 AND fv.version_number = $2
	`, fileID, version).Scan(&content)
	return content, err
}

func (p *PoolWrapper) CreateUser(ctx context.Context, email, username, passwordHash string) (string, error) {
	var userID string
	err := p.Pool.QueryRow(ctx, `
		INSERT INTO users (email, username, password_hash)
		VALUES ($1, $2, $3)
		RETURNING id::text
	`, email, username, passwordHash).Scan(&userID)
	return userID, err
}

func (p *PoolWrapper) ShareFile(ctx context.Context, fileID, ownerID, targetUserID, level string) error {
	if err := CheckFileAccess(ctx, p.Pool, ownerID, fileID, PermissionAdmin); err != nil {
		var actualOwner string
		if ownerErr := p.Pool.QueryRow(ctx, `SELECT owner_id::text FROM files WHERE id = $1`, fileID).Scan(&actualOwner); ownerErr != nil || actualOwner != ownerID {
			return err
		}
	}
	_, err := p.Pool.Exec(ctx, `
		INSERT INTO permissions (file_id, user_id, level)
		VALUES ($1, $2, $3)
		ON CONFLICT (file_id, user_id) DO UPDATE SET level = EXCLUDED.level
	`, fileID, targetUserID, level)
	return err
}
