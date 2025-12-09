// FileVault Version Control Service
// Authors: dyelubay, bsandykb
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	versionv1 "github.com/dyelubay/filevault/gen/go/version/v1"
	"github.com/dyelubay/filevault/pkg/db"
	"github.com/dyelubay/filevault/pkg/diff"
	"github.com/dyelubay/filevault/pkg/grpcutil"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type VersionServer struct {
	versionv1.UnimplementedVersionServiceServer
	pool *pgxpool.Pool
	log  *slog.Logger
}

func NewVersionServer(pool *pgxpool.Pool, log *slog.Logger) *VersionServer {
	return &VersionServer{pool: pool, log: log}
}

func (s *VersionServer) GetFileHistory(ctx context.Context, req *versionv1.GetFileHistoryRequest) (*versionv1.GetFileHistoryResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if err := db.CheckFileAccess(ctx, s.pool, userID, req.GetFileId(), db.PermissionRead); err != nil {
		return mapHistoryError(err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT version_number, hash, size, author_id::text, comment,
			EXTRACT(EPOCH FROM created_at)::bigint
		FROM file_versions
		WHERE file_id = $1
		ORDER BY version_number DESC
	`, req.GetFileId())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "query history: %v", err)
	}
	defer rows.Close()

	var versions []*versionv1.VersionEntry
	for rows.Next() {
		var entry versionv1.VersionEntry
		if err := rows.Scan(&entry.VersionNumber, &entry.Hash, &entry.Size, &entry.AuthorId, &entry.Comment, &entry.CreatedAt); err != nil {
			return nil, status.Errorf(codes.Internal, "scan version: %v", err)
		}
		versions = append(versions, &entry)
	}

	return &versionv1.GetFileHistoryResponse{Versions: versions}, nil
}

func (s *VersionServer) GetVersion(ctx context.Context, req *versionv1.GetVersionRequest) (*versionv1.GetVersionResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if err := db.CheckFileAccess(ctx, s.pool, userID, req.GetFileId(), db.PermissionRead); err != nil {
		return mapGetVersionError(err)
	}

	var entry versionv1.VersionEntry
	err = s.pool.QueryRow(ctx, `
		SELECT version_number, hash, size, author_id::text, comment,
			EXTRACT(EPOCH FROM created_at)::bigint
		FROM file_versions
		WHERE file_id = $1 AND version_number = $2
	`, req.GetFileId(), req.GetVersionNumber()).Scan(
		&entry.VersionNumber, &entry.Hash, &entry.Size, &entry.AuthorId, &entry.Comment, &entry.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "version not found")
		}
		return nil, status.Errorf(codes.Internal, "get version: %v", err)
	}

	return &versionv1.GetVersionResponse{Version: &entry}, nil
}

func (s *VersionServer) CompareVersions(ctx context.Context, req *versionv1.CompareVersionsRequest) (*versionv1.CompareVersionsResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if err := db.CheckFileAccess(ctx, s.pool, userID, req.GetFileId(), db.PermissionRead); err != nil {
		return mapCompareError(err)
	}

	hashA, sizeA, contentA, err := s.fetchVersionContent(ctx, req.GetFileId(), req.GetVersionA())
	if err != nil {
		return nil, err
	}
	hashB, sizeB, contentB, err := s.fetchVersionContent(ctx, req.GetFileId(), req.GetVersionB())
	if err != nil {
		return nil, err
	}

	resp := &versionv1.CompareVersionsResponse{
		Identical: hashA == hashB,
		SizeA:     sizeA,
		SizeB:     sizeB,
		HashA:     hashA,
		HashB:     hashB,
	}

	if !resp.Identical {
		resp.DiffLines = diff.CompareText(string(contentA), string(contentB))
	}

	return resp, nil
}

func (s *VersionServer) RevertToVersion(ctx context.Context, req *versionv1.RevertToVersionRequest) (*versionv1.RevertToVersionResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if err := db.CheckFileAccess(ctx, s.pool, userID, req.GetFileId(), db.PermissionEdit); err != nil {
		return mapRevertError(err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "begin tx: %v", err)
	}
	defer tx.Rollback(ctx)

	var currentVersion int32
	if err := tx.QueryRow(ctx, `SELECT current_version FROM files WHERE id = $1 FOR UPDATE`, req.GetFileId()).Scan(&currentVersion); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "file not found")
		}
		return nil, status.Errorf(codes.Internal, "lock file: %v", err)
	}

	expected := req.GetExpectedVersion()
	if expected > 0 && expected != currentVersion {
		return nil, status.Error(codes.FailedPrecondition, "version conflict: file was modified by another user")
	}

	var hash string
	var size int64
	err = tx.QueryRow(ctx, `
		SELECT hash, size FROM file_versions
		WHERE file_id = $1 AND version_number = $2
	`, req.GetFileId(), req.GetTargetVersion()).Scan(&hash, &size)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "target version not found")
		}
		return nil, status.Errorf(codes.Internal, "get target version: %v", err)
	}

	newVersion := currentVersion + 1
	comment := req.GetComment()
	if strings.TrimSpace(comment) == "" {
		comment = fmt.Sprintf("Reverted to version %d", req.GetTargetVersion())
	}

	if _, err := tx.Exec(ctx, `
		UPDATE files SET current_version = $1, latest_hash = $2, size = $3, updated_at = NOW()
		WHERE id = $4
	`, newVersion, hash, size, req.GetFileId()); err != nil {
		return nil, status.Errorf(codes.Internal, "update file: %v", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO file_versions (file_id, version_number, hash, size, author_id, comment)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, req.GetFileId(), newVersion, hash, size, userID, comment); err != nil {
		return nil, status.Errorf(codes.Internal, "insert version: %v", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, status.Errorf(codes.Internal, "commit tx: %v", err)
	}

	return &versionv1.RevertToVersionResponse{
		NewVersionNumber: newVersion,
		Hash:             hash,
	}, nil
}

func (s *VersionServer) fetchVersionContent(ctx context.Context, fileID string, version int32) (hash string, size int64, content []byte, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT fv.hash, fv.size, b.data
		FROM file_versions fv
		JOIN blobs b ON b.hash = fv.hash
		WHERE fv.file_id = $1 AND fv.version_number = $2
	`, fileID, version).Scan(&hash, &size, &content)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", 0, nil, status.Error(codes.NotFound, "version not found")
		}
		return "", 0, nil, status.Errorf(codes.Internal, "fetch version content: %v", err)
	}
	return hash, size, content, nil
}

func mapHistoryError(err error) (*versionv1.GetFileHistoryResponse, error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return nil, status.Error(codes.NotFound, "file not found")
	case errors.Is(err, db.ErrForbidden):
		return nil, status.Error(codes.PermissionDenied, "access denied")
	default:
		return nil, status.Errorf(codes.Internal, "access check: %v", err)
	}
}

func mapGetVersionError(err error) (*versionv1.GetVersionResponse, error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return nil, status.Error(codes.NotFound, "file not found")
	case errors.Is(err, db.ErrForbidden):
		return nil, status.Error(codes.PermissionDenied, "access denied")
	default:
		return nil, status.Errorf(codes.Internal, "access check: %v", err)
	}
}

func mapCompareError(err error) (*versionv1.CompareVersionsResponse, error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return nil, status.Error(codes.NotFound, "file not found")
	case errors.Is(err, db.ErrForbidden):
		return nil, status.Error(codes.PermissionDenied, "access denied")
	default:
		return nil, status.Errorf(codes.Internal, "access check: %v", err)
	}
}

func mapRevertError(err error) (*versionv1.RevertToVersionResponse, error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return nil, status.Error(codes.NotFound, "file not found")
	case errors.Is(err, db.ErrForbidden):
		return nil, status.Error(codes.PermissionDenied, "access denied")
	default:
		return nil, status.Errorf(codes.Internal, "access check: %v", err)
	}
}
