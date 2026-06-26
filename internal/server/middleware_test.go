package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"wellspiking.ai/platform/kasm-manager/internal/security"
)

func TestRecoverySecureHeadersAndRequestIDMiddleware(t *testing.T) {
	handler := requestIDMiddleware(secureHeadersMiddleware(recoverMiddleware(http.HandlerFunc(
		func(http.ResponseWriter, *http.Request) {
			panic("sensitive panic detail")
		},
	))))
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/panic", nil))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get(requestIDHeader) == "" {
		t.Fatal("request ID header missing")
	}
	if recorder.Header().Get("X-Content-Type-Options") != "nosniff" ||
		recorder.Header().Get("X-Frame-Options") != "DENY" ||
		recorder.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("security headers = %#v", recorder.Header())
	}
	if recorder.Body.String() == "sensitive panic detail" {
		t.Fatal("panic detail leaked")
	}
}

func TestHealthAndReadinessHandlers(t *testing.T) {
	passwordHash, err := security.HashPassword("correct-password")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	router, err := NewRouter(Config{
		AdminUsername: "admin",
		PasswordHash:  passwordHash,
		Sessions: security.NewSessionManager(
			[]byte("01234567890123456789012345678901"),
			15*time.Minute,
			8*time.Hour,
			time.Now,
		),
		CSRF:           security.NewCSRFManager([]byte("abcdefghijklmnopqrstuvwxyz123456")),
		LoginLimiter:   security.NewLoginLimiter(5, 15*time.Minute, 15*time.Minute, time.Now),
		HealthCheck:    func(*http.Request) error { return nil },
		ReadinessCheck: func(*http.Request) error { return errors.New("kubernetes unavailable") },
	})
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}

	health := httptest.NewRecorder()
	router.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if health.Code != http.StatusOK {
		t.Fatalf("health status = %d body=%s", health.Code, health.Body.String())
	}

	ready := httptest.NewRecorder()
	router.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if ready.Code != http.StatusServiceUnavailable {
		t.Fatalf("ready status = %d body=%s", ready.Code, ready.Body.String())
	}
}
