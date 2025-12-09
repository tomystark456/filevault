// FileVault Team Collaboration Service
// Authors: dyelubay, bsandykb
package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	teamv1 "github.com/dyelubay/filevault/gen/go/team/v1"
	"github.com/dyelubay/filevault/pkg/db"
	"github.com/dyelubay/filevault/pkg/grpcutil"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type TeamServer struct {
	teamv1.UnimplementedTeamServiceServer
	pool *pgxpool.Pool
	log  *slog.Logger
}

func NewTeamServer(pool *pgxpool.Pool, log *slog.Logger) *TeamServer {
	return &TeamServer{pool: pool, log: log}
}

func (s *TeamServer) CreateTeam(ctx context.Context, req *teamv1.CreateTeamRequest) (*teamv1.CreateTeamResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.GetName())
	if name == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "begin tx: %v", err)
	}
	defer tx.Rollback(ctx)

	var team teamv1.Team
	err = tx.QueryRow(ctx, `
		INSERT INTO teams (name, owner_id)
		VALUES ($1, $2)
		RETURNING id::text, name, owner_id::text, EXTRACT(EPOCH FROM created_at)::bigint
	`, name, userID).Scan(&team.Id, &team.Name, &team.OwnerId, &team.CreatedAt)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "create team: %v", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO team_members (team_id, user_id, role) VALUES ($1, $2, 'admin')
	`, team.Id, userID); err != nil {
		return nil, status.Errorf(codes.Internal, "add owner member: %v", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, status.Errorf(codes.Internal, "commit tx: %v", err)
	}

	return &teamv1.CreateTeamResponse{Team: &team}, nil
}

func (s *TeamServer) AddMember(ctx context.Context, req *teamv1.AddMemberRequest) (*teamv1.AddMemberResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	var ownerID string
	err = s.pool.QueryRow(ctx, `SELECT owner_id::text FROM teams WHERE id = $1`, req.GetTeamId()).Scan(&ownerID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "team not found")
		}
		return nil, status.Errorf(codes.Internal, "query team: %v", err)
	}
	if ownerID != userID {
		return nil, status.Error(codes.PermissionDenied, "only team owner can add members")
	}

	var memberID, username string
	err = s.pool.QueryRow(ctx, `
		SELECT id::text, username FROM users WHERE email = $1
	`, strings.ToLower(strings.TrimSpace(req.GetMemberEmail()))).Scan(&memberID, &username)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		return nil, status.Errorf(codes.Internal, "query user: %v", err)
	}

	role := teamRoleToDB(req.GetRole())
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO team_members (team_id, user_id, role) VALUES ($1, $2, $3)
		ON CONFLICT (team_id, user_id) DO UPDATE SET role = EXCLUDED.role
	`, req.GetTeamId(), memberID, role); err != nil {
		return nil, status.Errorf(codes.Internal, "add member: %v", err)
	}

	return &teamv1.AddMemberResponse{
		Member: &teamv1.TeamMember{
			UserId:   memberID,
			Username: username,
			Role:     req.GetRole(),
		},
	}, nil
}

func (s *TeamServer) ListTeams(ctx context.Context, req *teamv1.ListTeamsRequest) (*teamv1.ListTeamsResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT t.id::text, t.name, t.owner_id::text, EXTRACT(EPOCH FROM t.created_at)::bigint
		FROM teams t
		WHERE t.owner_id = $1
		   OR EXISTS (SELECT 1 FROM team_members tm WHERE tm.team_id = t.id AND tm.user_id = $1)
		ORDER BY t.created_at DESC
	`, userID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list teams: %v", err)
	}
	defer rows.Close()

	var teams []*teamv1.Team
	for rows.Next() {
		var team teamv1.Team
		if err := rows.Scan(&team.Id, &team.Name, &team.OwnerId, &team.CreatedAt); err != nil {
			return nil, status.Errorf(codes.Internal, "scan team: %v", err)
		}
		teams = append(teams, &team)
	}
	return &teamv1.ListTeamsResponse{Teams: teams}, nil
}

func (s *TeamServer) ShareFile(ctx context.Context, req *teamv1.ShareFileRequest) (*teamv1.ShareFileResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if err := db.CheckFileAccess(ctx, s.pool, userID, req.GetFileId(), db.PermissionAdmin); err != nil {
		if !errors.Is(err, db.ErrForbidden) {
			return mapShareError(err)
		}
		var ownerID string
		if ownerErr := s.pool.QueryRow(ctx, `SELECT owner_id::text FROM files WHERE id = $1`, req.GetFileId()).Scan(&ownerID); ownerErr != nil || ownerID != userID {
			return mapShareError(db.ErrForbidden)
		}
	}

	var targetUserID, username string
	err = s.pool.QueryRow(ctx, `
		SELECT id::text, username FROM users WHERE email = $1
	`, strings.ToLower(strings.TrimSpace(req.GetTargetUserEmail()))).Scan(&targetUserID, &username)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "target user not found")
		}
		return nil, status.Errorf(codes.Internal, "query user: %v", err)
	}

	level := permissionLevelToDB(req.GetLevel())
	var perm teamv1.FilePermission
	err = s.pool.QueryRow(ctx, `
		INSERT INTO permissions (file_id, user_id, level)
		VALUES ($1, $2, $3)
		ON CONFLICT (file_id, user_id) DO UPDATE SET level = EXCLUDED.level
		RETURNING id::text, file_id::text, user_id::text, level::text, EXTRACT(EPOCH FROM created_at)::bigint
	`, req.GetFileId(), targetUserID, level).Scan(
		&perm.Id, &perm.FileId, &perm.UserId, &level, &perm.CreatedAt,
	)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "share file: %v", err)
	}
	perm.Username = username
	perm.Level = req.GetLevel()

	return &teamv1.ShareFileResponse{Permission: &perm}, nil
}

func (s *TeamServer) ListPermissions(ctx context.Context, req *teamv1.ListPermissionsRequest) (*teamv1.ListPermissionsResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if err := db.CheckFileAccess(ctx, s.pool, userID, req.GetFileId(), db.PermissionRead); err != nil {
		return mapListPermError(err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT p.id::text, p.file_id::text, p.user_id::text, u.username, p.level::text,
			EXTRACT(EPOCH FROM p.created_at)::bigint
		FROM permissions p
		JOIN users u ON u.id = p.user_id
		WHERE p.file_id = $1
		ORDER BY p.created_at DESC
	`, req.GetFileId())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list permissions: %v", err)
	}
	defer rows.Close()

	var permissions []*teamv1.FilePermission
	for rows.Next() {
		var perm teamv1.FilePermission
		var level string
		if err := rows.Scan(&perm.Id, &perm.FileId, &perm.UserId, &perm.Username, &level, &perm.CreatedAt); err != nil {
			return nil, status.Errorf(codes.Internal, "scan permission: %v", err)
		}
		perm.Level = permissionLevelFromDB(level)
		permissions = append(permissions, &perm)
	}
	return &teamv1.ListPermissionsResponse{Permissions: permissions}, nil
}

func (s *TeamServer) RevokePermission(ctx context.Context, req *teamv1.RevokePermissionRequest) (*teamv1.RevokePermissionResponse, error) {
	userID, err := grpcutil.RequireUser(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if err := db.CheckFileAccess(ctx, s.pool, userID, req.GetFileId(), db.PermissionAdmin); err != nil {
		if !errors.Is(err, db.ErrForbidden) {
			return mapRevokeError(err)
		}
		var ownerID string
		if ownerErr := s.pool.QueryRow(ctx, `SELECT owner_id::text FROM files WHERE id = $1`, req.GetFileId()).Scan(&ownerID); ownerErr != nil || ownerID != userID {
			return mapRevokeError(db.ErrForbidden)
		}
	}

	tag, err := s.pool.Exec(ctx, `
		DELETE FROM permissions WHERE file_id = $1 AND user_id = $2
	`, req.GetFileId(), req.GetTargetUserId())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "revoke permission: %v", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, status.Error(codes.NotFound, "permission not found")
	}
	return &teamv1.RevokePermissionResponse{Success: true}, nil
}

func teamRoleToDB(role teamv1.TeamRole) string {
	if role == teamv1.TeamRole_TEAM_ROLE_ADMIN {
		return "admin"
	}
	return "member"
}

func permissionLevelToDB(level teamv1.PermissionLevel) string {
	switch level {
	case teamv1.PermissionLevel_PERMISSION_LEVEL_EDIT:
		return "edit"
	case teamv1.PermissionLevel_PERMISSION_LEVEL_ADMIN:
		return "admin"
	default:
		return "read"
	}
}

func permissionLevelFromDB(level string) teamv1.PermissionLevel {
	switch level {
	case "edit":
		return teamv1.PermissionLevel_PERMISSION_LEVEL_EDIT
	case "admin":
		return teamv1.PermissionLevel_PERMISSION_LEVEL_ADMIN
	default:
		return teamv1.PermissionLevel_PERMISSION_LEVEL_READ
	}
}

func mapShareError(err error) (*teamv1.ShareFileResponse, error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return nil, status.Error(codes.NotFound, "file not found")
	case errors.Is(err, db.ErrForbidden):
		return nil, status.Error(codes.PermissionDenied, "access denied")
	default:
		return nil, status.Errorf(codes.Internal, "access check: %v", err)
	}
}

func mapListPermError(err error) (*teamv1.ListPermissionsResponse, error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return nil, status.Error(codes.NotFound, "file not found")
	case errors.Is(err, db.ErrForbidden):
		return nil, status.Error(codes.PermissionDenied, "access denied")
	default:
		return nil, status.Errorf(codes.Internal, "access check: %v", err)
	}
}

func mapRevokeError(err error) (*teamv1.RevokePermissionResponse, error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return nil, status.Error(codes.NotFound, "file not found")
	case errors.Is(err, db.ErrForbidden):
		return nil, status.Error(codes.PermissionDenied, "access denied")
	default:
		return nil, status.Errorf(codes.Internal, "access check: %v", err)
	}
}
