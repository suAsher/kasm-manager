package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"time"

	platformmetrics "wellspiking.ai/platform/kasm-manager/internal/metrics"
	"wellspiking.ai/platform/kasm-manager/internal/security"
)

type authHandler struct {
	config Config
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (handler authHandler) login(writer http.ResponseWriter, request *http.Request) {
	setNoStore(writer)
	ip := clientIP(request)
	if allowed, retryAfter := handler.config.LoginLimiter.Allow(ip); !allowed {
		platformmetrics.Default.RecordLoginFailure("rate_limited")
		writer.Header().Set("Retry-After", strconv.Itoa(max(1, int(retryAfter.Seconds()))))
		writeError(writer, http.StatusTooManyRequests, "RATE_LIMITED", "Too many login attempts")
		return
	}

	if !isJSON(request.Header.Get("Content-Type")) {
		writeError(writer, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json")
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, 4096)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	var payload loginRequest
	if err := decoder.Decode(&payload); err != nil {
		writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "Invalid login request")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "Invalid login request")
		return
	}

	usernameMatches := subtle.ConstantTimeCompare(
		[]byte(payload.Username),
		[]byte(handler.config.AdminUsername),
	) == 1
	passwordMatches := security.VerifyPassword(handler.config.PasswordHash, payload.Password)
	if !usernameMatches || !passwordMatches {
		handler.config.LoginLimiter.RecordFailure(ip)
		platformmetrics.Default.RecordLoginFailure("invalid_credentials")
		writeError(writer, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Invalid username or password")
		return
	}
	handler.config.LoginLimiter.Reset(ip)

	token, claims, err := handler.config.Sessions.New(handler.config.AdminUsername)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "SESSION_ERROR", "Could not create session")
		return
	}
	setSessionCookie(
		writer,
		handler.config.sessionCookieName(),
		token,
		claims.AbsoluteExpiresAt,
		handler.config.Sessions.AbsoluteTimeout(),
		handler.config.cookieSecure(),
	)
	writeSuccess(writer, http.StatusOK, map[string]string{
		"username": claims.Subject,
	})
}

func (handler authHandler) session(writer http.ResponseWriter, request *http.Request) {
	setNoStore(writer)
	token, claims, err := handler.authenticate(request)
	if err != nil {
		writeError(writer, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
		return
	}
	_ = token

	refreshedToken, refreshedClaims, err := handler.config.Sessions.Refresh(claims)
	if err != nil {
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
	writeSuccess(writer, http.StatusOK, map[string]any{
		"username":  refreshedClaims.Subject,
		"expiresAt": refreshedClaims.AbsoluteExpiresAt,
	})
}

func (handler authHandler) csrf(writer http.ResponseWriter, request *http.Request) {
	setNoStore(writer)
	_, claims, err := handler.authenticate(request)
	if err != nil {
		writeError(writer, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
		return
	}
	token, err := handler.config.CSRF.Issue(claims.ID)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "CSRF_ERROR", "Could not create CSRF token")
		return
	}
	http.SetCookie(writer, &http.Cookie{
		Name:     handler.config.csrfCookieName(),
		Value:    token,
		Path:     "/",
		Secure:   handler.config.cookieSecure(),
		HttpOnly: false,
		SameSite: http.SameSiteStrictMode,
	})
	writeSuccess(writer, http.StatusOK, map[string]string{"token": token})
}

func (handler authHandler) logout(writer http.ResponseWriter, request *http.Request) {
	setNoStore(writer)
	_, claims, err := handler.authenticate(request)
	if err != nil {
		writeError(writer, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
		return
	}
	csrfCookie, err := request.Cookie(handler.config.csrfCookieName())
	if err != nil || handler.config.CSRF.Verify(
		claims.ID,
		request.Header.Get("X-CSRF-Token"),
		csrfCookie.Value,
	) != nil {
		writeError(writer, http.StatusForbidden, "CSRF_INVALID", "Invalid CSRF token")
		return
	}
	clearCookie(writer, handler.config.sessionCookieName(), handler.config.cookieSecure(), true)
	clearCookie(writer, handler.config.csrfCookieName(), handler.config.cookieSecure(), false)
	writeSuccess(writer, http.StatusOK, map[string]bool{"loggedOut": true})
}

func (handler authHandler) authenticate(
	request *http.Request,
) (string, security.SessionClaims, error) {
	cookie, err := request.Cookie(handler.config.sessionCookieName())
	if err != nil || cookie.Value == "" {
		return "", security.SessionClaims{}, errors.New("session cookie is missing")
	}
	claims, err := handler.config.Sessions.Verify(cookie.Value)
	if err != nil {
		return "", security.SessionClaims{}, err
	}
	return cookie.Value, claims, nil
}

func setSessionCookie(
	writer http.ResponseWriter,
	name string,
	token string,
	expiresAt time.Time,
	absoluteTimeout time.Duration,
	secure bool,
) {
	http.SetCookie(writer, &http.Cookie{
		Name:     name,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		MaxAge:   int(absoluteTimeout.Seconds()),
		Secure:   secure,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

func clearCookie(writer http.ResponseWriter, name string, secure bool, httpOnly bool) {
	http.SetCookie(writer, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
		Secure:   secure,
		HttpOnly: httpOnly,
		SameSite: http.SameSiteStrictMode,
	})
}

func isJSON(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	return err == nil && mediaType == "application/json"
}

func clientIP(request *http.Request) string {
	host, _, err := net.SplitHostPort(request.RemoteAddr)
	if err != nil {
		return request.RemoteAddr
	}
	if parsed := net.ParseIP(host); parsed != nil {
		return parsed.String()
	}
	return host
}

func setNoStore(writer http.ResponseWriter) {
	writer.Header().Set("Cache-Control", "no-store, private")
}
