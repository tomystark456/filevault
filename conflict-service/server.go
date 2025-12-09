// FileVault Conflict Resolution Service
// Authors: dyelubay, bsandykb
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	conflictv1 "github.com/dyelubay/filevault/gen/go/conflict/v1"
	"github.com/dyelubay/filevault/pkg/db"
	"github.com/dyelubay/filevault/pkg/diff"
	"github.com/dyelubay/filevault/pkg/grpcutil"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type ConflictServer struct {
	conflictv1.UnimplementedConflictServiceServer
	pool *pgxpool.Pool
	log  *slog.Logger
}

func NewConflictServer(pool *pgxpool.Pool, log *slog.Logger) *ConflictServer {
	return &ConflictServer{pool: pool, log: log}
}

func (s *ConflictServer) DetectConflict(ctx context.Context, req *conflictv1.DetectConflictRequest) (*conflictv1.DetectConflictResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if err := db.CheckFileAccess(ctx, s.pool, userID, req.GetFileId(), db.PermissionEdit); err != nil {
		return mapDetectError(err)
	}

	var currentVersion int32
	err = s.pool.QueryRow(ctx, `SELECT current_version FROM files WHERE id = $1`, req.GetFileId()).Scan(&currentVersion)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "file not found")
		}
		return nil, status.Errorf(codes.Internal, "query file: %v", err)
	}

	expected := req.GetExpectedVersion()
	hasConflict := expected > 0 && expected != currentVersion
	message := "no conflict detected"
	if hasConflict {
		message = fmt.Sprintf("conflict: expected version %d but current is %d", expected, currentVersion)
	}

	return &conflictv1.DetectConflictResponse{
		HasConflict:     hasConflict,
		CurrentVersion:  currentVersion,
		ExpectedVersion: expected,
		Message:         message,
	}, nil
}

func (s *ConflictServer) SuggestMerge(ctx context.Context, req *conflictv1.SuggestMergeRequest) (*conflictv1.SuggestMergeResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if err := db.CheckFileAccess(ctx, s.pool, userID, req.GetFileId(), db.PermissionEdit); err != nil {
		return mapMergeError(err)
	}

	baseVersion := req.GetBaseVersion()
	if baseVersion <= 0 {
		return nil, status.Error(codes.InvalidArgument, "base_version is required")
	}

	var currentVersion int32
	if err := s.pool.QueryRow(ctx, `SELECT current_version FROM files WHERE id = $1`, req.GetFileId()).Scan(&currentVersion); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "file not found")
		}
		return nil, status.Errorf(codes.Internal, "query file: %v", err)
	}

	baseContent, err := s.fetchVersionText(ctx, req.GetFileId(), baseVersion)
	if err != nil {
		return nil, err
	}
	remoteContent, err := s.fetchVersionText(ctx, req.GetFileId(), currentVersion)
	if err != nil {
		return nil, err
	}

	merged, ok := diff.MergeText(baseContent, string(req.GetLocalContent()), remoteContent)
	if !ok {
		return &conflictv1.SuggestMergeResponse{
			MergePossible: false,
			Message:       "automatic merge not possible; manual resolution required",
		}, nil
	}

	return &conflictv1.SuggestMergeResponse{
		MergePossible: true,
		MergedContent: []byte(merged),
		Message:       "merge suggestion generated successfully",
	}, nil
}

func (s *ConflictServer) fetchVersionText(ctx context.Context, fileID string, version int32) (string, error) {
	var content []byte
	err := s.pool.QueryRow(ctx, `
		SELECT b.data FROM file_versions fv
		JOIN blobs b ON b.hash = fv.hash
		WHERE fv.file_id = $1 AND fv.version_number = $2
	`, fileID, version).Scan(&content)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", status.Error(codes.NotFound, "version not found")
		}
		return "", status.Errorf(codes.Internal, "fetch version: %v", err)
	}
	return string(content), nil
}

func mapDetectError(err error) (*conflictv1.DetectConflictResponse, error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return nil, status.Error(codes.NotFound, "file not found")
	case errors.Is(err, db.ErrForbidden):
		return nil, status.Error(codes.PermissionDenied, "access denied")
	default:
		return nil, status.Errorf(codes.Internal, "access check: %v", err)
	}
}

func mapMergeError(err error) (*conflictv1.SuggestMergeResponse, error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return nil, status.Error(codes.NotFound, "file not found")
	case errors.Is(err, db.ErrForbidden):
		return nil, status.Error(codes.PermissionDenied, "access denied")
	default:
		return nil, status.Errorf(codes.Internal, "access check: %v", err)
	}
}
