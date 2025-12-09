// Package handler provides REST response helpers for the FileVault gateway.
// Authors: dyelubay, bsandykb
package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func writeJSON(w http.ResponseWriter, statusCode int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, statusCode int, message string) {
	writeJSON(w, statusCode, map[string]string{"error": message})
}

func writeGRPCError(w http.ResponseWriter, err error) {
	st, ok := status.FromError(err)
	if !ok {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	switch st.Code() {
	case codes.InvalidArgument:
		writeError(w, http.StatusBadRequest, st.Message())
	case codes.Unauthenticated:
		writeError(w, http.StatusUnauthorized, st.Message())
	case codes.PermissionDenied:
		writeError(w, http.StatusForbidden, st.Message())
	case codes.NotFound:
		writeError(w, http.StatusNotFound, st.Message())
	case codes.AlreadyExists:
		writeError(w, http.StatusConflict, st.Message())
	case codes.FailedPrecondition:
		writeError(w, http.StatusConflict, st.Message())
	case codes.ResourceExhausted:
		writeError(w, http.StatusRequestEntityTooLarge, friendlyGRPCMessage(st.Message()))
	default:
		writeError(w, http.StatusInternalServerError, friendlyGRPCMessage(st.Message()))
	}
}

func friendlyGRPCMessage(message string) string {
	if strings.Contains(message, "message larger than max") {
		return "Файл слишком большой для загрузки (лимит 64 МБ)"
	}
	return message
}
