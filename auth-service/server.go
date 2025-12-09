// FileVault Authentication Service
// Authors: dyelubay, bsandykb
package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	authv1 "github.com/dyelubay/filevault/gen/go/auth/v1"
	pkgauth "github.com/dyelubay/filevault/pkg/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type AuthServer struct {
	authv1.UnimplementedAuthServiceServer
	pool   *pgxpool.Pool
	tokens *pkgauth.TokenManager
	log    *slog.Logger
}

func NewAuthServer(pool *pgxpool.Pool, jwtSecret string, log *slog.Logger) *AuthServer {
	return &AuthServer{
		pool:   pool,
		tokens: pkgauth.NewTokenManager(jwtSecret),
		log:    log,
	}
}

func (s *AuthServer) Register(ctx context.Context, req *authv1.RegisterRequest) (*authv1.RegisterResponse, error) {
	email := strings.TrimSpace(strings.ToLower(req.GetEmail()))
	username := strings.TrimSpace(req.GetUsername())
	password := req.GetPassword()

	if email == "" || username == "" || len(password) < 8 {
		return nil, status.Error(codes.InvalidArgument, "email, username and password (min 8 chars) are required")
	}

	hash, err := pkgauth.HashPassword(password)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "hash password: %v", err)
	}

	var userID string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO users (email, username, password_hash)
		VALUES ($1, $2, $3)
		RETURNING id::text
	`, email, username, hash).Scan(&userID)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate") {
			return nil, status.Error(codes.AlreadyExists, "email already registered")
		}
		return nil, status.Errorf(codes.Internal, "create user: %v", err)
	}

	return &authv1.RegisterResponse{
		UserId:   userID,
		Email:    email,
		Username: username,
	}, nil
}

func (s *AuthServer) Login(ctx context.Context, req *authv1.LoginRequest) (*authv1.LoginResponse, error) {
	email := strings.TrimSpace(strings.ToLower(req.GetEmail()))
	password := req.GetPassword()

	var userID, username, passwordHash string
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, username, password_hash FROM users WHERE email = $1
	`, email).Scan(&userID, &username, &passwordHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.Unauthenticated, "invalid credentials")
		}
		return nil, status.Errorf(codes.Internal, "query user: %v", err)
	}

	if err := pkgauth.CheckPassword(passwordHash, password); err != nil {
		return nil, status.Error(codes.Unauthenticated, "invalid credentials")
	}

	token, err := s.tokens.IssueToken(userID, username)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "issue token: %v", err)
	}

	return &authv1.LoginResponse{
		Token:    token,
		UserId:   userID,
		Username: username,
	}, nil
}

func (s *AuthServer) ValidateToken(ctx context.Context, req *authv1.ValidateTokenRequest) (*authv1.ValidateTokenResponse, error) {
	claims, err := s.tokens.ValidateToken(req.GetToken())
	if err != nil {
		return &authv1.ValidateTokenResponse{Valid: false}, nil
	}
	return &authv1.ValidateTokenResponse{
		Valid:    true,
		UserId:   claims.UserID,
		Username: claims.Username,
	}, nil
}
