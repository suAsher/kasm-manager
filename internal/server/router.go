package server

import (
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"wellspiking.ai/platform/kasm-manager/internal/security"
)

const (
	SessionCookieName = "__Host-kasm_session"
	CSRFCookieName    = "__Host-kasm_csrf"
)

type Config struct {
	AdminUsername string
	PasswordHash  string
	Sessions      *security.SessionManager
	CSRF          *security.CSRFManager
	LoginLimiter  *security.LoginLimiter
}

func NewRouter(config Config) (http.Handler, error) {
	if config.AdminUsername == "" ||
		config.PasswordHash == "" ||
		config.Sessions == nil ||
		config.CSRF == nil ||
		config.LoginLimiter == nil {
		return nil, fmt.Errorf("administrator authentication configuration is incomplete")
	}
	if err := config.Sessions.Validate(); err != nil {
		return nil, fmt.Errorf("invalid session configuration: %w", err)
	}
	if err := config.CSRF.Validate(); err != nil {
		return nil, fmt.Errorf("invalid CSRF configuration: %w", err)
	}
	if !config.LoginLimiter.Validate() {
		return nil, fmt.Errorf("invalid login limiter configuration")
	}

	handler := authHandler{config: config}
	router := chi.NewRouter()
	router.Route("/api/auth", func(router chi.Router) {
		router.Post("/login", handler.login)
		router.Post("/logout", handler.logout)
		router.Get("/session", handler.session)
		router.Get("/csrf", handler.csrf)
	})
	return router, nil
}
