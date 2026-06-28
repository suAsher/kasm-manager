package server

import (
	"fmt"
	"io/fs"
	"net/http"

	"github.com/go-chi/chi/v5"

	"wellspiking.ai/platform/kasm-manager/internal/platform"
	"wellspiking.ai/platform/kasm-manager/internal/security"
)

const (
	SessionCookieName         = "__Host-kasm_session"
	CSRFCookieName            = "__Host-kasm_csrf"
	insecureSessionCookieName = "kasm_session"
	insecureCSRFCookieName    = "kasm_csrf"
)

type Config struct {
	AdminUsername       string
	PasswordHash        string
	Sessions            *security.SessionManager
	CSRF                *security.CSRFManager
	HealthCheck         HealthCheck
	LoginLimiter        *security.LoginLimiter
	ReadinessCheck      HealthCheck
	StaticAssets        fs.FS
	InsecureCookies     bool
	Workspaces          platform.WorkspaceService
	Operations          platform.OperationsService
	PermissionInitImage string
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
	router.Use(recoverMiddleware)
	router.Use(secureHeadersMiddleware)
	router.Use(requestIDMiddleware)
	router.Use(apiMetricsMiddleware)
	router.Get("/healthz", healthHandler(config.HealthCheck))
	router.Get("/readyz", healthHandler(config.ReadinessCheck))
	router.Route("/api/auth", func(router chi.Router) {
		router.Post("/login", handler.login)
		router.Post("/logout", handler.logout)
		router.Get("/session", handler.session)
		router.Get("/csrf", handler.csrf)
	})
	if config.Workspaces != nil {
		workspaceHandler := workspaceHandler{
			service:             config.Workspaces,
			permissionInitImage: config.PermissionInitImage,
		}
		router.Route("/api/workspaces", func(router chi.Router) {
			router.Use(handler.requireSession)
			router.Get("/", workspaceHandler.list)
			router.With(handler.requireCSRF).Post("/", workspaceHandler.create)
			router.With(handler.requireCSRF).Post("/batch", workspaceHandler.batchCreate)
			router.With(handler.requireCSRF).Post("/preview", workspaceHandler.preview)
			router.Get("/{namespace}/{name}", workspaceHandler.get)
			router.With(handler.requireCSRF).Patch("/{namespace}/{name}", workspaceHandler.update)
			router.With(handler.requireCSRF).Delete("/{namespace}/{name}", workspaceHandler.delete)
			router.With(handler.requireCSRF).Post(
				"/{namespace}/{name}/actions/{action}",
				workspaceHandler.action,
			)
			router.Get("/{namespace}/{name}/credentials", workspaceHandler.credentials)
			router.Get("/{namespace}/{name}/logs", workspaceHandler.logs)
		})
	}
	if config.Operations != nil {
		operationsHandler := operationsHandler{service: config.Operations}
		router.Group(func(router chi.Router) {
			router.Use(handler.requireSession)
			router.Route("/api/templates", func(router chi.Router) {
				router.Get("/", operationsHandler.listTemplates)
				router.With(handler.requireCSRF).Post("/", operationsHandler.createTemplate)
				router.With(handler.requireCSRF).Patch("/{name}", operationsHandler.updateTemplate)
				router.With(handler.requireCSRF).Delete("/{name}", operationsHandler.deleteTemplate)
			})
			router.Route("/api/volumes", func(router chi.Router) {
				router.Get("/", operationsHandler.listVolumes)
				router.With(handler.requireCSRF).Patch(
					"/{namespace}/{name}",
					operationsHandler.resizeVolume,
				)
				router.With(handler.requireCSRF).Delete(
					"/{namespace}/{name}",
					operationsHandler.deleteVolume,
				)
			})
			router.Get("/api/discovery", operationsHandler.discovery)
			router.With(handler.requireCSRF).Post(
				"/api/discovery/adopt",
				operationsHandler.adoptionPlan,
			)
			router.Get("/api/namespaces", operationsHandler.namespaces)
			router.Get("/api/cluster/capabilities", operationsHandler.capabilities)
			router.Get("/api/settings", operationsHandler.getSettings)
			router.With(handler.requireCSRF).Patch("/api/settings", operationsHandler.updateSettings)
			router.Get("/api/audit-events", operationsHandler.auditEvents)
		})
	}
	if config.StaticAssets != nil {
		router.NotFound(staticHandler(config.StaticAssets).ServeHTTP)
	}
	return router, nil
}

func (config Config) sessionCookieName() string {
	if config.InsecureCookies {
		return insecureSessionCookieName
	}
	return SessionCookieName
}

func (config Config) csrfCookieName() string {
	if config.InsecureCookies {
		return insecureCSRFCookieName
	}
	return CSRFCookieName
}

func (config Config) cookieSecure() bool {
	return !config.InsecureCookies
}
