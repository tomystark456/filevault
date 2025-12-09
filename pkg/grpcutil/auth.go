// Package grpcutil provides gRPC helpers for FileVault services.
// Authors: dyelubay, bsandykb
package grpcutil

import (
	"context"
	"strings"

	pkgauth "github.com/dyelubay/filevault/pkg/auth"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	AuthorizationKey  = "authorization"
	InternalTokenKey  = "x-internal-token"
	bearerTokenPrefix = "Bearer "
)

type authContextKey struct{}

// AuthInfo holds authenticated user details from a validated JWT.
type AuthInfo struct {
	UserID   string
	Username string
}

type bearerTokenKey struct{}

// AuthPublicMethods are gRPC methods that do not require JWT authentication.
var AuthPublicMethods = map[string]struct{}{
	"/auth.v1.AuthService/Register":      {},
	"/auth.v1.AuthService/Login":         {},
	"/auth.v1.AuthService/ValidateToken": {},
}

// ContextWithBearerToken stores a JWT for outgoing gRPC client calls.
func ContextWithBearerToken(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, bearerTokenKey{}, token)
}

// ContextWithInternalToken attaches the gateway internal token for audit LogAction calls.
func ContextWithInternalToken(ctx context.Context, token string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, InternalTokenKey, token)
}

// WithAuth stores authenticated user info in the request context.
func WithAuth(ctx context.Context, userID, username string) context.Context {
	return context.WithValue(ctx, authContextKey{}, AuthInfo{UserID: userID, Username: username})
}

// AuthFromContext returns authenticated user info set by the server auth interceptor.
func AuthFromContext(ctx context.Context) (AuthInfo, bool) {
	info, ok := ctx.Value(authContextKey{}).(AuthInfo)
	return info, ok && info.UserID != ""
}

// RequireUser returns the authenticated user ID and rejects impersonation attempts.
func RequireUser(ctx context.Context, requestedUserID string) (string, error) {
	info, ok := AuthFromContext(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, "authentication required")
	}
	if requestedUserID != "" && requestedUserID != info.UserID {
		return "", status.Error(codes.PermissionDenied, "user_id mismatch")
	}
	return info.UserID, nil
}

// RequireUserWithName returns authenticated user ID and username.
func RequireUserWithName(ctx context.Context, requestedUserID string) (userID, username string, err error) {
	info, ok := AuthFromContext(ctx)
	if !ok {
		return "", "", status.Error(codes.Unauthenticated, "authentication required")
	}
	if requestedUserID != "" && requestedUserID != info.UserID {
		return "", "", status.Error(codes.PermissionDenied, "user_id mismatch")
	}
	return info.UserID, info.Username, nil
}

// UnaryServerAuthInterceptor validates JWT bearer tokens on protected gRPC methods.
func UnaryServerAuthInterceptor(tokens *pkgauth.TokenManager, publicMethods map[string]struct{}) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if publicMethods != nil {
			if _, ok := publicMethods[info.FullMethod]; ok {
				return handler(ctx, req)
			}
		}

		token, err := bearerTokenFromContext(ctx)
		if err != nil {
			return nil, err
		}

		claims, err := tokens.ValidateToken(token)
		if err != nil {
			return nil, status.Error(codes.Unauthenticated, "invalid token")
		}

		ctx = WithAuth(ctx, claims.UserID, claims.Username)
		return handler(ctx, req)
	}
}

// UnaryAuditAuthInterceptor protects audit RPCs: LogAction requires internal token, ListAuditLogs requires JWT.
func UnaryAuditAuthInterceptor(tokens *pkgauth.TokenManager, internalToken string) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		switch info.FullMethod {
		case "/audit.v1.AuditService/LogAction":
			if internalToken == "" || internalTokenFromContext(ctx) != internalToken {
				return nil, status.Error(codes.Unauthenticated, "invalid internal token")
			}
			return handler(ctx, req)
		default:
			token, err := bearerTokenFromContext(ctx)
			if err != nil {
				return nil, err
			}
			claims, err := tokens.ValidateToken(token)
			if err != nil {
				return nil, status.Error(codes.Unauthenticated, "invalid token")
			}
			ctx = WithAuth(ctx, claims.UserID, claims.Username)
			return handler(ctx, req)
		}
	}
}

// UnaryClientBearerInterceptor forwards stored bearer tokens to downstream gRPC services.
func UnaryClientBearerInterceptor() grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if token, ok := ctx.Value(bearerTokenKey{}).(string); ok && token != "" {
			ctx = metadata.AppendToOutgoingContext(ctx, AuthorizationKey, bearerTokenPrefix+token)
		}
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}

func bearerTokenFromContext(ctx context.Context) (string, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, "missing metadata")
	}
	values := md.Get(AuthorizationKey)
	if len(values) == 0 {
		return "", status.Error(codes.Unauthenticated, "missing authorization")
	}
	value := values[0]
	if !strings.HasPrefix(value, bearerTokenPrefix) {
		return "", status.Error(codes.Unauthenticated, "invalid authorization format")
	}
	token := strings.TrimPrefix(value, bearerTokenPrefix)
	if token == "" {
		return "", status.Error(codes.Unauthenticated, "empty token")
	}
	return token, nil
}

func internalTokenFromContext(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	values := md.Get(InternalTokenKey)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}
