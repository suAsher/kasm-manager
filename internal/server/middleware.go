package server

import (
	"context"
	"net/http"
	"strings"
	"time"

	platformmetrics "wellspiking.ai/platform/kasm-manager/internal/metrics"
	"wellspiking.ai/platform/kasm-manager/internal/platform"
	"wellspiking.ai/platform/kasm-manager/internal/security"
)

type contextKey string

const sessionClaimsKey contextKey = "session-claims"

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (recorder *statusRecorder) WriteHeader(status int) {
	recorder.status = status
	recorder.ResponseWriter.WriteHeader(status)
}

// Unwrap exposes the underlying writer to http.ResponseController. Without it
// the desktop proxy cannot hijack the connection for the WebSocket upgrade or
// clear the server's write deadline, and every session would drop.
func (recorder *statusRecorder) Unwrap() http.ResponseWriter {
	return recorder.ResponseWriter
}

func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				writeError(writer, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
			}
		}()
		next.ServeHTTP(writer, request)
	})
}

func secureHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		header := writer.Header()
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("X-Frame-Options", "DENY")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Cross-Origin-Opener-Policy", "same-origin")
		next.ServeHTTP(writer, request)
	})
}

func apiMetricsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		started := time.Now()
		recorder := &statusRecorder{ResponseWriter: writer, status: http.StatusOK}
		next.ServeHTTP(recorder, request)
		if strings.HasPrefix(request.URL.Path, "/api/") {
			platformmetrics.Default.ObserveAPIRequest(
				request.Method,
				metricRoute(request.URL.Path),
				platformmetrics.StatusClass(recorder.status),
				time.Since(started),
			)
		}
	})
}

func metricRoute(requestPath string) string {
	switch {
	case strings.HasPrefix(requestPath, "/api/auth/"):
		return "/api/auth/*"
	case strings.HasPrefix(requestPath, "/api/workspaces/"):
		return "/api/workspaces/*"
	case strings.HasPrefix(requestPath, "/api/templates/"):
		return "/api/templates/*"
	case strings.HasPrefix(requestPath, "/api/volumes/"):
		return "/api/volumes/*"
	case strings.HasPrefix(requestPath, "/api/discovery"):
		return "/api/discovery"
	default:
		return requestPath
	}
}

func (handler authHandler) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, claims, err := handler.authenticate(request)
		if err != nil {
			setNoStore(writer)
			writeError(writer, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return
		}
		refreshedToken, refreshedClaims, err := handler.config.Sessions.Refresh(claims)
		if err != nil {
			setNoStore(writer)
			writeError(writer, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return
		}
		setSessionCookie(
			writer,
			handler.config.sessionCookieName(),
			refreshedToken,
			refreshedClaims.AbsoluteExpiresAt,
			handler.config.Sessions.AbsoluteTimeout(),
			handler.config.cookieSecure(),
		)
		contextWithClaims := context.WithValue(
			request.Context(),
			sessionClaimsKey,
			refreshedClaims,
		)
		contextWithClaims = platform.WithActor(contextWithClaims, refreshedClaims.Subject)
		next.ServeHTTP(writer, request.WithContext(contextWithClaims))
	})
}

func (handler authHandler) requireCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		claims, ok := sessionClaimsFromContext(request.Context())
		if !ok {
			writeError(writer, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return
		}
		cookie, err := request.Cookie(handler.config.csrfCookieName())
		if err != nil || handler.config.CSRF.Verify(
			claims.ID,
			request.Header.Get("X-CSRF-Token"),
			cookie.Value,
		) != nil {
			writeError(writer, http.StatusForbidden, "CSRF_INVALID", "Invalid CSRF token")
			return
		}
		next.ServeHTTP(writer, request)
	})
}

func sessionClaimsFromContext(ctx context.Context) (security.SessionClaims, bool) {
	claims, ok := ctx.Value(sessionClaimsKey).(security.SessionClaims)
	return claims, ok
}
