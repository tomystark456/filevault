// FileVault File Management Service
// Authors: dyelubay, bsandykb
package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	filev1 "github.com/dyelubay/filevault/gen/go/file/v1"
	pkgauth "github.com/dyelubay/filevault/pkg/auth"
	"github.com/dyelubay/filevault/pkg/db"
	"github.com/dyelubay/filevault/pkg/grpcutil"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type FileServer struct {
	filev1.UnimplementedFileServiceServer
	pool *pgxpool.Pool
	log  *slog.Logger
}

func NewFileServer(pool *pgxpool.Pool, log *slog.Logger) *FileServer {
	return &FileServer{pool: pool, log: log}
}

func (s *FileServer) UploadFile(ctx context.Context, req *filev1.UploadFileRequest) (*filev1.UploadFileResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	content := req.GetContent()
	if len(content) == 0 {
		return nil, status.Error(codes.InvalidArgument, "content is required")
	}

	hash := pkgauth.HashContent(content)
	deduplicated := false

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "begin tx: %v", err)
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `
		INSERT INTO blobs (hash, data, size) VALUES ($1, $2, $3)
		ON CONFLICT (hash) DO NOTHING
	`, hash, content, int64(len(content)))
	if err != nil {
		return nil, status.Errorf(codes.Internal, "insert blob: %v", err)
	}
	if tag.RowsAffected() == 0 {
		deduplicated = true
	}

	fileID := strings.TrimSpace(req.GetFileId())
	name := strings.TrimSpace(req.GetName())
	contentType := req.GetContentType()
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	var fileMeta filev1.FileMetadata
	var versionNumber int32

	if fileID == "" {
		if name == "" {
			return nil, status.Error(codes.InvalidArgument, "name is required for new files")
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO files (name, owner_id, content_type, current_version, latest_hash, size)
			VALUES ($1, $2, $3, 1, $4, $5)
			RETURNING id::text, name, owner_id::text, content_type, current_version, size, latest_hash,
				EXTRACT(EPOCH FROM created_at)::bigint, EXTRACT(EPOCH FROM updated_at)::bigint
		`, name, userID, contentType, hash, int64(len(content))).Scan(
			&fileMeta.Id, &fileMeta.Name, &fileMeta.OwnerId, &fileMeta.ContentType,
			&fileMeta.CurrentVersion, &fileMeta.Size, &fileMeta.LatestHash,
			&fileMeta.CreatedAt, &fileMeta.UpdatedAt,
		)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "create file: %v", err)
		}
		versionNumber = 1
	} else {
		if err := db.CheckFileAccessTx(ctx, tx, userID, fileID, db.PermissionEdit); err != nil {
			return mapDBError(err)
		}

		var currentVersion int32
		err = tx.QueryRow(ctx, `
			SELECT current_version FROM files WHERE id = $1 FOR UPDATE
		`, fileID).Scan(&currentVersion)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, status.Error(codes.NotFound, "file not found")
			}
			return nil, status.Errorf(codes.Internal, "lock file: %v", err)
		}

		expected := req.GetExpectedVersion()
		if expected > 0 && expected != currentVersion {
			return nil, status.Error(codes.FailedPrecondition, "version conflict: file was modified by another user")
		}

		versionNumber = currentVersion + 1
		err = tx.QueryRow(ctx, `
			UPDATE files
			SET current_version = $1, latest_hash = $2, size = $3, updated_at = NOW()
			WHERE id = $4
			RETURNING id::text, name, owner_id::text, content_type, current_version, size, latest_hash,
				EXTRACT(EPOCH FROM created_at)::bigint, EXTRACT(EPOCH FROM updated_at)::bigint
		`, versionNumber, hash, int64(len(content)), fileID).Scan(
			&fileMeta.Id, &fileMeta.Name, &fileMeta.OwnerId, &fileMeta.ContentType,
			&fileMeta.CurrentVersion, &fileMeta.Size, &fileMeta.LatestHash,
			&fileMeta.CreatedAt, &fileMeta.UpdatedAt,
		)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "update file: %v", err)
		}
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO file_versions (file_id, version_number, hash, size, author_id, comment)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, fileMeta.Id, versionNumber, hash, int64(len(content)), userID, req.GetComment()); err != nil {
		return nil, status.Errorf(codes.Internal, "insert version: %v", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, status.Errorf(codes.Internal, "commit tx: %v", err)
	}

	return &filev1.UploadFileResponse{
		File:          &fileMeta,
		VersionNumber: versionNumber,
		Hash:          hash,
		Deduplicated:  deduplicated,
	}, nil
}

func (s *FileServer) GetFile(ctx context.Context, req *filev1.GetFileRequest) (*filev1.GetFileResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if err := db.CheckFileAccess(ctx, s.pool, userID, req.GetFileId(), db.PermissionRead); err != nil {
		return mapGetFileError(err)
	}

	fileMeta, err := s.fetchFileMeta(ctx, req.GetFileId())
	if err != nil {
		return nil, err
	}
	return &filev1.GetFileResponse{File: fileMeta}, nil
}

func (s *FileServer) ListFiles(ctx context.Context, req *filev1.ListFilesRequest) (*filev1.ListFilesResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT f.id::text, f.name, f.owner_id::text, f.content_type, f.current_version,
			f.size, f.latest_hash, EXTRACT(EPOCH FROM f.created_at)::bigint, EXTRACT(EPOCH FROM f.updated_at)::bigint
		FROM files f
		WHERE f.owner_id = $1
		   OR EXISTS (SELECT 1 FROM permissions p WHERE p.file_id = f.id AND p.user_id = $1)
		ORDER BY f.updated_at DESC
	`, userID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list files: %v", err)
	}
	defer rows.Close()

	var files []*filev1.FileMetadata
	for rows.Next() {
		var meta filev1.FileMetadata
		if err := rows.Scan(
			&meta.Id, &meta.Name, &meta.OwnerId, &meta.ContentType, &meta.CurrentVersion,
			&meta.Size, &meta.LatestHash, &meta.CreatedAt, &meta.UpdatedAt,
		); err != nil {
			return nil, status.Errorf(codes.Internal, "scan file: %v", err)
		}
		files = append(files, &meta)
	}

	return &filev1.ListFilesResponse{Files: files}, nil
}

func (s *FileServer) DownloadVersion(ctx context.Context, req *filev1.DownloadVersionRequest) (*filev1.DownloadVersionResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if err := db.CheckFileAccess(ctx, s.pool, userID, req.GetFileId(), db.PermissionRead); err != nil {
		return mapDownloadError(err)
	}

	version := req.GetVersionNumber()
	if version <= 0 {
		var current int32
		if err := s.pool.QueryRow(ctx, `SELECT current_version FROM files WHERE id = $1`, req.GetFileId()).Scan(&current); err != nil {
			return nil, status.Errorf(codes.Internal, "get current version: %v", err)
		}
		version = current
	}

	var hash, contentType string
	var content []byte
	var storedSize int64
	err = s.pool.QueryRow(ctx, `
		SELECT fv.hash, b.data, f.content_type, fv.version_number, fv.size
		FROM file_versions fv
		JOIN blobs b ON b.hash = fv.hash
		JOIN files f ON f.id = fv.file_id
		WHERE fv.file_id = $1 AND fv.version_number = $2
	`, req.GetFileId(), version).Scan(&hash, &content, &contentType, &version, &storedSize)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "version not found")
		}
		return nil, status.Errorf(codes.Internal, "download version: %v", err)
	}

	if computed := pkgauth.HashContent(content); computed != hash {
		return nil, status.Error(codes.Internal, "content integrity check failed")
	}
	if int64(len(content)) != storedSize {
		return nil, status.Error(codes.Internal, "content size mismatch")
	}

	return &filev1.DownloadVersionResponse{
		Content:       content,
		ContentType:   contentType,
		Hash:          hash,
		VersionNumber: version,
	}, nil
}

func (s *FileServer) DeleteFile(ctx context.Context, req *filev1.DeleteFileRequest) (*filev1.DeleteFileResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if err := db.CheckFileAccess(ctx, s.pool, userID, req.GetFileId(), db.PermissionAdmin); err != nil {
		if errors.Is(err, db.ErrForbidden) {
			var ownerID string
			ownerErr := s.pool.QueryRow(ctx, `SELECT owner_id::text FROM files WHERE id = $1`, req.GetFileId()).Scan(&ownerID)
			if ownerErr == nil && ownerID == userID {
				// owner can delete even without explicit admin permission
			} else {
				return mapDeleteError(err)
			}
		} else {
			return mapDeleteError(err)
		}
	}

	tag, err := s.pool.Exec(ctx, `DELETE FROM files WHERE id = $1`, req.GetFileId())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "delete file: %v", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, status.Error(codes.NotFound, "file not found")
	}
	return &filev1.DeleteFileResponse{Success: true}, nil
}

func (s *FileServer) fetchFileMeta(ctx context.Context, fileID string) (*filev1.FileMetadata, error) {
	var meta filev1.FileMetadata
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, name, owner_id::text, content_type, current_version, size, latest_hash,
			EXTRACT(EPOCH FROM created_at)::bigint, EXTRACT(EPOCH FROM updated_at)::bigint
		FROM files WHERE id = $1
	`, fileID).Scan(
		&meta.Id, &meta.Name, &meta.OwnerId, &meta.ContentType, &meta.CurrentVersion,
		&meta.Size, &meta.LatestHash, &meta.CreatedAt, &meta.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "file not found")
		}
		return nil, status.Errorf(codes.Internal, "fetch file: %v", err)
	}
	return &meta, nil
}

func mapDBError(err error) (*filev1.UploadFileResponse, error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return nil, status.Error(codes.NotFound, "file not found")
	case errors.Is(err, db.ErrForbidden):
		return nil, status.Error(codes.PermissionDenied, "access denied")
	default:
		return nil, status.Errorf(codes.Internal, "access check: %v", err)
	}
}

func mapGetFileError(err error) (*filev1.GetFileResponse, error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return nil, status.Error(codes.NotFound, "file not found")
	case errors.Is(err, db.ErrForbidden):
		return nil, status.Error(codes.PermissionDenied, "access denied")
	default:
		return nil, status.Errorf(codes.Internal, "access check: %v", err)
	}
}

func mapDownloadError(err error) (*filev1.DownloadVersionResponse, error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return nil, status.Error(codes.NotFound, "file not found")
	case errors.Is(err, db.ErrForbidden):
		return nil, status.Error(codes.PermissionDenied, "access denied")
	default:
		return nil, status.Errorf(codes.Internal, "access check: %v", err)
	}
}

func mapDeleteError(err error) (*filev1.DeleteFileResponse, error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return nil, status.Error(codes.NotFound, "file not found")
	case errors.Is(err, db.ErrForbidden):
		return nil, status.Error(codes.PermissionDenied, "access denied")
	default:
		return nil, status.Errorf(codes.Internal, "access check: %v", err)
	}
}
