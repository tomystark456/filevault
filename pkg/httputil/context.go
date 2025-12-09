// Package httputil provides HTTP context helpers for FileVault.
// Authors: dyelubay, bsandykb
package httputil

import "context"

type contextKey string

const (
	userIDKey   contextKey = "user_id"
	usernameKey contextKey = "username"
	tokenKey    contextKey = "token"
)

func ContextWithUser(ctx context.Context, userID, username string) context.Context {
	ctx = context.WithValue(ctx, userIDKey, userID)
	return context.WithValue(ctx, usernameKey, username)
}

func ContextWithToken(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, tokenKey, token)
}

func TokenFromContext(ctx context.Context) (string, bool) {
	token, ok := ctx.Value(tokenKey).(string)
	return token, ok && token != ""
}

func UserFromContext(ctx context.Context) (userID, username string, ok bool) {
	userID, ok = ctx.Value(userIDKey).(string)
	if !ok || userID == "" {
		return "", "", false
	}
	username, _ = ctx.Value(usernameKey).(string)
	return userID, username, true
}
