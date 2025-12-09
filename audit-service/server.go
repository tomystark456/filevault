// FileVault Audit and Logging Service
// Authors: dyelubay, bsandykb
package main

import (
	"context"
	"errors"
	"log/slog"

	auditv1 "github.com/dyelubay/filevault/gen/go/audit/v1"
	"github.com/dyelubay/filevault/pkg/db"
	"github.com/dyelubay/filevault/pkg/grpcutil"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type AuditServer struct {
	auditv1.UnimplementedAuditServiceServer
	pool *pgxpool.Pool
	log  *slog.Logger
}

func NewAuditServer(pool *pgxpool.Pool, log *slog.Logger) *AuditServer {
	return &AuditServer{pool: pool, log: log}
}

func (s *AuditServer) LogAction(ctx context.Context, req *auditv1.LogActionRequest) (*auditv1.LogActionResponse, error) {
	var logID string
	userID := req.GetUserId()
	if userID == "" {
		userID = "00000000-0000-0000-0000-000000000000"
	}

	err := s.pool.QueryRow(ctx, `
		INSERT INTO audit_logs (user_id, username, action, resource_type, resource_id, details)
		VALUES (NULLIF($1, '00000000-0000-0000-0000-000000000000')::uuid, $2, $3, $4, $5, $6)
		RETURNING id::text
	`, userID, req.GetUsername(), auditActionToDB(req.GetAction()), req.GetResourceType(), req.GetResourceId(), req.GetDetails()).Scan(&logID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "log action: %v", err)
	}

	return &auditv1.LogActionResponse{LogId: logID}, nil
}

func (s *AuditServer) ListAuditLogs(ctx context.Context, req *auditv1.ListAuditLogsRequest) (*auditv1.ListAuditLogsResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}

	if req.GetResourceId() != "" {
		if err := db.CheckFileAccess(ctx, s.pool, userID, req.GetResourceId(), db.PermissionRead); err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return &auditv1.ListAuditLogsResponse{Logs: nil}, nil
			}
			if errors.Is(err, db.ErrForbidden) {
				return nil, status.Error(codes.PermissionDenied, "access denied")
			}
			return nil, status.Errorf(codes.Internal, "access check: %v", err)
		}
	}

	limit := req.GetLimit()
	if limit <= 0 || limit > 100 {
		limit = 50
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id::text, COALESCE(user_id::text, ''), username, action::text, resource_type, resource_id, details,
			EXTRACT(EPOCH FROM created_at)::bigint
		FROM audit_logs
		WHERE (
			user_id = $1::uuid
			OR (
				resource_type = 'file'
				AND resource_id IN (
					SELECT f.id::text FROM files f WHERE f.owner_id = $1
					UNION
					SELECT p.file_id::text FROM permissions p WHERE p.user_id = $1
				)
			)
		)
		AND ($2 = '' OR resource_id = $2)
		ORDER BY created_at DESC
		LIMIT $3
	`, userID, req.GetResourceId(), limit)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list audit logs: %v", err)
	}
	defer rows.Close()

	var logs []*auditv1.AuditLogEntry
	for rows.Next() {
		var entry auditv1.AuditLogEntry
		var action string
		if err := rows.Scan(&entry.Id, &entry.UserId, &entry.Username, &action, &entry.ResourceType, &entry.ResourceId, &entry.Details, &entry.CreatedAt); err != nil {
			return nil, status.Errorf(codes.Internal, "scan audit log: %v", err)
		}
		entry.Action = auditActionFromDB(action)
		logs = append(logs, &entry)
	}

	return &auditv1.ListAuditLogsResponse{Logs: logs}, nil
}

func auditActionToDB(action auditv1.AuditAction) string {
	switch action {
	case auditv1.AuditAction_AUDIT_ACTION_UPLOAD:
		return "upload"
	case auditv1.AuditAction_AUDIT_ACTION_EDIT:
		return "edit"
	case auditv1.AuditAction_AUDIT_ACTION_DELETE:
		return "delete"
	case auditv1.AuditAction_AUDIT_ACTION_REVERT:
		return "revert"
	case auditv1.AuditAction_AUDIT_ACTION_PERMISSION_CHANGE:
		return "permission_change"
	case auditv1.AuditAction_AUDIT_ACTION_LOGIN:
		return "login"
	case auditv1.AuditAction_AUDIT_ACTION_REGISTER:
		return "register"
	default:
		return "edit"
	}
}

func auditActionFromDB(action string) auditv1.AuditAction {
	switch action {
	case "upload":
		return auditv1.AuditAction_AUDIT_ACTION_UPLOAD
	case "edit":
		return auditv1.AuditAction_AUDIT_ACTION_EDIT
	case "delete":
		return auditv1.AuditAction_AUDIT_ACTION_DELETE
	case "revert":
		return auditv1.AuditAction_AUDIT_ACTION_REVERT
	case "permission_change":
		return auditv1.AuditAction_AUDIT_ACTION_PERMISSION_CHANGE
	case "login":
		return auditv1.AuditAction_AUDIT_ACTION_LOGIN
	case "register":
		return auditv1.AuditAction_AUDIT_ACTION_REGISTER
	default:
		return auditv1.AuditAction_AUDIT_ACTION_UNSPECIFIED
	}
}
