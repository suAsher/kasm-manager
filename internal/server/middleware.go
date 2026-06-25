package server

import (
	"context"
	"net/http"

	"wellspiking.ai/platform/kasm-manager/internal/platform"
	"wellspiking.ai/platform/kasm-manager/internal/security"
)

type contextKey string

const sessionClaimsKey contextKey = "session-claims"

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
			refreshedToken,
			refreshedClaims.AbsoluteExpiresAt,
			handler.config.Sessions.AbsoluteTimeout(),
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
		cookie, err := request.Cookie(CSRFCookieName)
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
