// Package middleware holds the HTTP middlewares shared by the services: authentication, request ids, access log and panic recovery.
package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/model"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/problem"
)

type contextKey string

const (
	contextKeyUserID    contextKey = "user_id"
	contextKeyRequestID contextKey = "request_id"
)

// RequireAuth rejects requests whose Authorization header does not carry a valid user ID (a UUID) and makes the authenticated user available to the handler through the request context.
func RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		raw := strings.TrimSpace(r.Header.Get("Authorization"))
		if raw == "" {
			problem.Write(rw, http.StatusUnauthorized, "missing_credentials",
				"the Authorization header must carry the caller's user id")

			return
		}

		userID, err := model.ParseUserID(raw)
		if err != nil {
			problem.Write(rw, http.StatusUnauthorized, "invalid_credentials", err.Error())

			return
		}

		next.ServeHTTP(rw, r.WithContext(context.WithValue(r.Context(), contextKeyUserID, userID)))
	})
}

// ReadUserID returns the authenticated user set by RequireAuth.
func ReadUserID(r *http.Request) model.UserID {
	userID, _ := r.Context().Value(contextKeyUserID).(model.UserID)

	return userID
}
