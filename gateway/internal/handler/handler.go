// Package handler provides REST handlers for the FileVault gateway.
// Authors: dyelubay, bsandykb
package handler

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	auditv1 "github.com/dyelubay/filevault/gen/go/audit/v1"
	authv1 "github.com/dyelubay/filevault/gen/go/auth/v1"
	conflictv1 "github.com/dyelubay/filevault/gen/go/conflict/v1"
	filev1 "github.com/dyelubay/filevault/gen/go/file/v1"
	teamv1 "github.com/dyelubay/filevault/gen/go/team/v1"
	versionv1 "github.com/dyelubay/filevault/gen/go/version/v1"
	"github.com/dyelubay/filevault/pkg/config"
	"github.com/dyelubay/filevault/pkg/grpcutil"
	"github.com/dyelubay/filevault/pkg/httputil"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type Handler struct {
	cfg         *config.Config
	log         *slog.Logger
	auth        authv1.AuthServiceClient
	files       filev1.FileServiceClient
	versions    versionv1.VersionServiceClient
	teams       teamv1.TeamServiceClient
	conflicts   conflictv1.ConflictServiceClient
	audit       auditv1.AuditServiceClient
	frontendDir string
}

func New(cfg *config.Config, log *slog.Logger) (*Handler, error) {
	authConn, err := grpcutil.NewClientConn(cfg.AuthServiceAddr, cfg.TLSEnabled, cfg.TLSCertFile)
	if err != nil {
		return nil, err
	}
	fileConn, err := grpcutil.NewClientConn(cfg.FileServiceAddr, cfg.TLSEnabled, cfg.TLSCertFile)
	if err != nil {
		return nil, err
	}
	versionConn, err := grpcutil.NewClientConn(cfg.VersionServiceAddr, cfg.TLSEnabled, cfg.TLSCertFile)
	if err != nil {
		return nil, err
	}
	teamConn, err := grpcutil.NewClientConn(cfg.TeamServiceAddr, cfg.TLSEnabled, cfg.TLSCertFile)
	if err != nil {
		return nil, err
	}
	conflictConn, err := grpcutil.NewClientConn(cfg.ConflictServiceAddr, cfg.TLSEnabled, cfg.TLSCertFile)
	if err != nil {
		return nil, err
	}
	auditConn, err := grpcutil.NewClientConn(cfg.AuditServiceAddr, cfg.TLSEnabled, cfg.TLSCertFile)
	if err != nil {
		return nil, err
	}

	return &Handler{
		cfg:         cfg,
		log:         log,
		auth:        authv1.NewAuthServiceClient(authConn),
		files:       filev1.NewFileServiceClient(fileConn),
		versions:    versionv1.NewVersionServiceClient(versionConn),
		teams:       teamv1.NewTeamServiceClient(teamConn),
		conflicts:   conflictv1.NewConflictServiceClient(conflictConn),
		audit:       auditv1.NewAuditServiceClient(auditConn),
		frontendDir: filepath.Join("frontend"),
	}, nil
}

func (h *Handler) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Logger)

	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "authors": "dyelubay, bsandykb"})
	})

	r.Route("/api", func(api chi.Router) {
		api.Post("/auth/register", h.handleRegister)
		api.Post("/auth/login", h.handleLogin)

		api.Group(func(protected chi.Router) {
			protected.Use(h.authMiddleware)
			protected.Get("/files", h.handleListFiles)
			protected.Post("/files", h.handleUploadFile)
			protected.Get("/files/{id}", h.handleGetFile)
			protected.Delete("/files/{id}", h.handleDeleteFile)
			protected.Get("/files/{id}/download", h.handleDownloadFile)
			protected.Get("/files/{id}/history", h.handleGetHistory)
			protected.Post("/files/{id}/revert", h.handleRevert)
			protected.Get("/files/{id}/compare", h.handleCompare)
			protected.Post("/files/{id}/conflict/detect", h.handleDetectConflict)
			protected.Post("/files/{id}/conflict/merge", h.handleSuggestMerge)
			protected.Get("/files/{id}/permissions", h.handleListPermissions)
			protected.Post("/files/{id}/permissions", h.handleShareFile)
			protected.Delete("/files/{id}/permissions/{userId}", h.handleRevokePermission)
			protected.Get("/teams", h.handleListTeams)
			protected.Post("/teams", h.handleCreateTeam)
			protected.Post("/teams/{id}/members", h.handleAddMember)
			protected.Get("/audit", h.handleListAudit)
		})
	})

	fileServer := http.FileServer(http.Dir(h.frontendDir))
	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(h.frontendDir, "index.html"))
	})
	r.Handle("/*", fileServer)

	return r
}

func (h *Handler) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if !strings.HasPrefix(authHeader, "Bearer ") {
			writeError(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		token := strings.TrimPrefix(authHeader, "Bearer ")
		resp, err := h.auth.ValidateToken(r.Context(), &authv1.ValidateTokenRequest{Token: token})
		if err != nil || !resp.GetValid() {
			writeError(w, http.StatusUnauthorized, "invalid token")
			return
		}
		ctx := httputil.ContextWithUser(r.Context(), resp.GetUserId(), resp.GetUsername())
		ctx = httputil.ContextWithToken(ctx, token)
		ctx = grpcutil.ContextWithBearerToken(ctx, token)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (h *Handler) userFromRequest(r *http.Request) (userID, username string) {
	if id, name, ok := httputil.UserFromContext(r.Context()); ok {
		return id, name
	}
	return "", ""
}

func (h *Handler) grpcContext(r *http.Request) context.Context {
	return r.Context()
}

func (h *Handler) handleRegister(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	resp, err := h.auth.Register(r.Context(), &authv1.RegisterRequest{
		Email:    body.Email,
		Username: body.Username,
		Password: body.Password,
	})
	if err != nil {
		writeGRPCError(w, err)
		return
	}

	h.logAudit(r.Context(), resp.GetUserId(), body.Username, auditv1.AuditAction_AUDIT_ACTION_REGISTER, "user", resp.GetUserId(), "user registered")
	writeJSON(w, http.StatusCreated, resp)
}

func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	resp, err := h.auth.Login(r.Context(), &authv1.LoginRequest{
		Email:    body.Email,
		Password: body.Password,
	})
	if err != nil {
		writeGRPCError(w, err)
		return
	}

	h.logAudit(r.Context(), resp.GetUserId(), resp.GetUsername(), auditv1.AuditAction_AUDIT_ACTION_LOGIN, "user", resp.GetUserId(), "user logged in")
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleListFiles(w http.ResponseWriter, r *http.Request) {
	userID, _ := h.userFromRequest(r)
	resp, err := h.files.ListFiles(h.grpcContext(r), &filev1.ListFilesRequest{UserId: userID})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleUploadFile(w http.ResponseWriter, r *http.Request) {
	userID, username := h.userFromRequest(r)
	maxUpload := int64(grpcutil.DefaultMaxMsgSize)
	if err := r.ParseMultipartForm(maxUpload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file is required")
		return
	}
	defer file.Close()

	content, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read file failed")
		return
	}
	if int64(len(content)) > maxUpload {
		writeError(w, http.StatusRequestEntityTooLarge, "Файл слишком большой для загрузки (лимит 64 МБ)")
		return
	}

	expectedVersion, _ := strconv.Atoi(r.FormValue("expected_version"))
	resp, err := h.files.UploadFile(h.grpcContext(r), &filev1.UploadFileRequest{
		UserId:          userID,
		Name:            header.Filename,
		Content:         content,
		ContentType:     header.Header.Get("Content-Type"),
		Comment:         r.FormValue("comment"),
		ExpectedVersion: int32(expectedVersion),
		FileId:          r.FormValue("file_id"),
	})
	if err != nil {
		writeGRPCError(w, err)
		return
	}

	action := auditv1.AuditAction_AUDIT_ACTION_UPLOAD
	if r.FormValue("file_id") != "" {
		action = auditv1.AuditAction_AUDIT_ACTION_EDIT
	}
	h.logAudit(h.grpcContext(r), userID, username, action, "file", resp.GetFile().GetId(), "file uploaded")

	writeJSON(w, http.StatusCreated, resp)
}

func (h *Handler) handleGetFile(w http.ResponseWriter, r *http.Request) {
	userID, _ := h.userFromRequest(r)
	fileID := chi.URLParam(r, "id")
	resp, err := h.files.GetFile(h.grpcContext(r), &filev1.GetFileRequest{UserId: userID, FileId: fileID})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleDeleteFile(w http.ResponseWriter, r *http.Request) {
	userID, username := h.userFromRequest(r)
	fileID := chi.URLParam(r, "id")
	resp, err := h.files.DeleteFile(h.grpcContext(r), &filev1.DeleteFileRequest{UserId: userID, FileId: fileID})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	h.logAudit(h.grpcContext(r), userID, username, auditv1.AuditAction_AUDIT_ACTION_DELETE, "file", fileID, "file deleted")
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleDownloadFile(w http.ResponseWriter, r *http.Request) {
	userID, _ := h.userFromRequest(r)
	fileID := chi.URLParam(r, "id")
	version, _ := strconv.Atoi(r.URL.Query().Get("version"))

	resp, err := h.files.DownloadVersion(h.grpcContext(r), &filev1.DownloadVersionRequest{
		UserId:        userID,
		FileId:        fileID,
		VersionNumber: int32(version),
	})
	if err != nil {
		writeGRPCError(w, err)
		return
	}

	w.Header().Set("Content-Type", resp.GetContentType())
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("X-Content-Hash", resp.GetHash())
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(resp.GetContent())
}

func (h *Handler) handleGetHistory(w http.ResponseWriter, r *http.Request) {
	userID, _ := h.userFromRequest(r)
	fileID := chi.URLParam(r, "id")
	resp, err := h.versions.GetFileHistory(h.grpcContext(r), &versionv1.GetFileHistoryRequest{UserId: userID, FileId: fileID})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleRevert(w http.ResponseWriter, r *http.Request) {
	userID, username := h.userFromRequest(r)
	fileID := chi.URLParam(r, "id")
	var body struct {
		TargetVersion   int32  `json:"target_version"`
		ExpectedVersion int32  `json:"expected_version"`
		Comment         string `json:"comment"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	resp, err := h.versions.RevertToVersion(h.grpcContext(r), &versionv1.RevertToVersionRequest{
		UserId:          userID,
		FileId:          fileID,
		TargetVersion:   body.TargetVersion,
		ExpectedVersion: body.ExpectedVersion,
		Comment:         body.Comment,
	})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	h.logAudit(h.grpcContext(r), userID, username, auditv1.AuditAction_AUDIT_ACTION_REVERT, "file", fileID, "file reverted")
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleCompare(w http.ResponseWriter, r *http.Request) {
	userID, _ := h.userFromRequest(r)
	fileID := chi.URLParam(r, "id")
	versionA, _ := strconv.Atoi(r.URL.Query().Get("a"))
	versionB, _ := strconv.Atoi(r.URL.Query().Get("b"))

	resp, err := h.versions.CompareVersions(h.grpcContext(r), &versionv1.CompareVersionsRequest{
		UserId:   userID,
		FileId:   fileID,
		VersionA: int32(versionA),
		VersionB: int32(versionB),
	})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleDetectConflict(w http.ResponseWriter, r *http.Request) {
	userID, _ := h.userFromRequest(r)
	fileID := chi.URLParam(r, "id")
	var body struct {
		ExpectedVersion int32 `json:"expected_version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	resp, err := h.conflicts.DetectConflict(h.grpcContext(r), &conflictv1.DetectConflictRequest{
		UserId:          userID,
		FileId:          fileID,
		ExpectedVersion: body.ExpectedVersion,
	})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleSuggestMerge(w http.ResponseWriter, r *http.Request) {
	userID, _ := h.userFromRequest(r)
	fileID := chi.URLParam(r, "id")
	var body struct {
		LocalContent []byte `json:"local_content"`
		BaseVersion  int32  `json:"base_version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	resp, err := h.conflicts.SuggestMerge(h.grpcContext(r), &conflictv1.SuggestMergeRequest{
		UserId:       userID,
		FileId:       fileID,
		LocalContent: body.LocalContent,
		BaseVersion:  body.BaseVersion,
	})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleListPermissions(w http.ResponseWriter, r *http.Request) {
	userID, _ := h.userFromRequest(r)
	fileID := chi.URLParam(r, "id")
	resp, err := h.teams.ListPermissions(h.grpcContext(r), &teamv1.ListPermissionsRequest{UserId: userID, FileId: fileID})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleShareFile(w http.ResponseWriter, r *http.Request) {
	userID, username := h.userFromRequest(r)
	fileID := chi.URLParam(r, "id")
	var body struct {
		Email string `json:"email"`
		Level string `json:"level"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	resp, err := h.teams.ShareFile(h.grpcContext(r), &teamv1.ShareFileRequest{
		UserId:          userID,
		FileId:          fileID,
		TargetUserEmail: body.Email,
		Level:           parsePermissionLevel(body.Level),
	})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	h.logAudit(h.grpcContext(r), userID, username, auditv1.AuditAction_AUDIT_ACTION_PERMISSION_CHANGE, "file", fileID, "permission shared")
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleRevokePermission(w http.ResponseWriter, r *http.Request) {
	userID, username := h.userFromRequest(r)
	fileID := chi.URLParam(r, "id")
	targetUserID := chi.URLParam(r, "userId")

	resp, err := h.teams.RevokePermission(h.grpcContext(r), &teamv1.RevokePermissionRequest{
		UserId:       userID,
		FileId:       fileID,
		TargetUserId: targetUserID,
	})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	h.logAudit(h.grpcContext(r), userID, username, auditv1.AuditAction_AUDIT_ACTION_PERMISSION_CHANGE, "file", fileID, "permission revoked")
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleListTeams(w http.ResponseWriter, r *http.Request) {
	userID, _ := h.userFromRequest(r)
	resp, err := h.teams.ListTeams(h.grpcContext(r), &teamv1.ListTeamsRequest{UserId: userID})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleCreateTeam(w http.ResponseWriter, r *http.Request) {
	userID, _ := h.userFromRequest(r)
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	resp, err := h.teams.CreateTeam(h.grpcContext(r), &teamv1.CreateTeamRequest{UserId: userID, Name: body.Name})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (h *Handler) handleAddMember(w http.ResponseWriter, r *http.Request) {
	userID, _ := h.userFromRequest(r)
	teamID := chi.URLParam(r, "id")
	var body struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	resp, err := h.teams.AddMember(h.grpcContext(r), &teamv1.AddMemberRequest{
		UserId:      userID,
		TeamId:      teamID,
		MemberEmail: body.Email,
		Role:        parseTeamRole(body.Role),
	})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleListAudit(w http.ResponseWriter, r *http.Request) {
	userID, _ := h.userFromRequest(r)
	resourceID := r.URL.Query().Get("resource_id")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))

	resp, err := h.audit.ListAuditLogs(h.grpcContext(r), &auditv1.ListAuditLogsRequest{
		UserId:     userID,
		ResourceId: resourceID,
		Limit:      int32(limit),
	})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) logAudit(ctx context.Context, userID, username string, action auditv1.AuditAction, resourceType, resourceID, details string) {
	auditCtx := grpcutil.ContextWithInternalToken(ctx, h.cfg.GatewayInternalToken)
	_, err := h.audit.LogAction(auditCtx, &auditv1.LogActionRequest{
		UserId:       userID,
		Username:     username,
		Action:       action,
		ResourceType: resourceType,
		ResourceId:   resourceID,
		Details:      details,
	})
	if err != nil {
		h.log.Warn("audit log failed", slog.Any("error", err))
	}
}

func parsePermissionLevel(level string) teamv1.PermissionLevel {
	switch strings.ToLower(level) {
	case "edit":
		return teamv1.PermissionLevel_PERMISSION_LEVEL_EDIT
	case "admin":
		return teamv1.PermissionLevel_PERMISSION_LEVEL_ADMIN
	default:
		return teamv1.PermissionLevel_PERMISSION_LEVEL_READ
	}
}

func parseTeamRole(role string) teamv1.TeamRole {
	if strings.ToLower(role) == "admin" {
		return teamv1.TeamRole_TEAM_ROLE_ADMIN
	}
	return teamv1.TeamRole_TEAM_ROLE_MEMBER
}
