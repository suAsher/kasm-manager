package server

import (
	"fmt"
	"io/fs"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/platform"
	"wellspiking.ai/platform/kasm-manager/internal/security"
)

const defaultRouteCacheTTL = 30 * time.Second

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

	// Portal wiring. When Grants and Routes are both set the manager also
	// serves as the single entry point for workspace sessions, which removes
	// the need for one published NodePort per desktop.
	Grants *security.GrantManager
	// Operators authorises desktop coordinators: watch and restart the desktops
	// in one namespace, with no access to the console or its API.
	Operators     *security.OperatorManager
	Routes        WorkspaceRouteResolver
	RouteCacheTTL time.Duration

	// ManagerNamespace is where this manager itself runs. Excluded from the
	// namespace picker: creating a desktop alongside the manager mixes user
	// workloads into the namespace that holds its secrets and session leases,
	// and nobody picking from a dropdown means to do that.
	ManagerNamespace string

	// DesktopSessions arbitrates desktop occupancy across replicas. Left nil
	// the proxy serves every request, which is the right behaviour for a
	// single-user install and for tests that do not exercise exclusivity.
	DesktopSessions DesktopSessionRegistry

	// Drain lets shutdown wait for desktop streams that are still running.
	// Left nil, shutdown does not wait and a rolling update disconnects
	// everyone — which is the behaviour this exists to remove.
	Drain *DrainTracker

	// TLS material for both listeners. Both files are set or neither is.
	TLSCertFile string
	TLSKeyFile  string

	// ConsoleBindAddress splits the console onto its own listener. Left empty
	// a single combined listener serves everything, which is the right shape
	// for a single-operator install but exposes the console login to anyone
	// who can reach the portal.
	ConsoleBindAddress string
}

func (config Config) validate() error {
	if config.AdminUsername == "" ||
		config.PasswordHash == "" ||
		config.Sessions == nil ||
		config.CSRF == nil ||
		config.LoginLimiter == nil {
		return fmt.Errorf("administrator authentication configuration is incomplete")
	}
	if err := config.Sessions.Validate(); err != nil {
		return fmt.Errorf("invalid session configuration: %w", err)
	}
	if err := config.CSRF.Validate(); err != nil {
		return fmt.Errorf("invalid CSRF configuration: %w", err)
	}
	if !config.LoginLimiter.Validate() {
		return fmt.Errorf("invalid login limiter configuration")
	}
	return nil
}

// NewPortalRouter builds the user-facing entry point: desktop sessions and
// nothing else.
//
// It deliberately omits the console UI, its static assets and the whole
// management API. Serving them on a public entry point would put an
// administrator login in front of every end user who trims the URL; here those
// routes do not exist at all, so the answer is a plain 404 rather than a login
// page. Administrators reach the console on its own listener.
func NewPortalRouter(config Config) (http.Handler, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}

	handler := authHandler{config: config}
	router := chi.NewRouter()
	router.Use(recoverMiddleware)
	router.Use(secureHeadersMiddleware)
	router.Use(requestIDMiddleware)
	router.Use(apiMetricsMiddleware)
	router.Get("/healthz", healthHandler(config.HealthCheck))
	router.Get("/readyz", healthHandler(config.ReadinessCheck))
	registerDesktopRoutes(router, handler)
	registerOperatorRoutes(router, handler)
	router.NotFound(func(writer http.ResponseWriter, _ *http.Request) {
		setNoStore(writer)
		writeError(writer, http.StatusNotFound, "NOT_FOUND", "Not found")
	})
	return router, nil
}

// NewRouter builds the administrator entry point: console, management API and
// the desktop proxy, so an operator can open a session straight from the list.
func NewRouter(config Config) (http.Handler, error) {
	if err := config.validate(); err != nil {
		return nil, err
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
			sessions:            config.DesktopSessionLister(),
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
		operationsHandler := operationsHandler{
			service:          config.Operations,
			managerNamespace: config.ManagerNamespace,
		}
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
			router.Get("/api/cluster/node-alerts", operationsHandler.nodeAlerts)
			router.Get("/api/settings", operationsHandler.getSettings)
			router.With(handler.requireCSRF).Patch("/api/settings", operationsHandler.updateSettings)
			router.Get("/api/audit-events", operationsHandler.auditEvents)
		})
	}
	registerDesktopRoutes(router, handler)
	registerOperatorRoutes(router, handler)
	registerAccessLinkRoutes(router, handler)
	registerOperatorLinkRoutes(router, handler)
	if config.StaticAssets != nil {
		router.NotFound(staticHandler(config.StaticAssets).ServeHTTP)
	}
	return router, nil
}

// registerDesktopRoutes mounts everything an end user touches: redeeming an
// access link and the session proxy itself. On the console router it must run
// before the static-asset fallback so desktop paths are not swallowed by the
// console's client-side router.
func registerDesktopRoutes(router chi.Router, handler authHandler) {
	config := handler.config
	if config.Grants == nil || config.Routes == nil {
		return
	}

	portal := portalHandler{auth: handler}
	router.Get(
		kasmv1alpha1.PortalAccessPrefix+"/{namespace}/{name}",
		portal.redeem,
	)

	ttl := config.RouteCacheTTL
	if ttl <= 0 {
		ttl = defaultRouteCacheTTL
	}
	proxy := newProxyHandler(
		handler,
		config.Routes,
		config.DesktopSessions,
		config.DesktopSessionRecorder(),
		config.Drain,
		ttl,
	)
	router.Handle(
		kasmv1alpha1.PortalDesktopPrefix+"/{namespace}/{name}",
		http.HandlerFunc(proxy.serve),
	)
	router.Handle(
		kasmv1alpha1.PortalDesktopPrefix+"/{namespace}/{name}/*",
		http.HandlerFunc(proxy.serve),
	)
}

// registerOperatorRoutes mounts the coordinator console.
//
// It lives on the same listener end users reach, because the person running a
// room of annotators should not need access to the administrator's listener to
// restart a stuck desktop.
func registerOperatorRoutes(router chi.Router, handler authHandler) {
	if handler.config.Operators == nil || handler.config.Workspaces == nil {
		return
	}
	operator := operatorHandler{
		auth:     handler,
		sessions: handler.config.DesktopSessionLister(),
		releaser: handler.config.DesktopSessionReleaser(),
	}
	router.Get(OperatorPrefix+"/{namespace}", operator.redeem)
	router.Get(OperatorPrefix+"/{namespace}/", operator.page)
	router.Get(OperatorPrefix+"/{namespace}/desktops", operator.list)
	router.Post(OperatorPrefix+"/{namespace}/desktops/{name}/restart", operator.restart)
	router.Post(OperatorPrefix+"/{namespace}/desktops/{name}/release", operator.release)
}

// registerOperatorLinkRoutes mounts the administrator API that mints operator
// links. Console only: issuing one is an administrator's decision.
func registerOperatorLinkRoutes(router chi.Router, handler authHandler) {
	if handler.config.Operators == nil {
		return
	}
	operator := operatorLinkHandler{auth: handler}
	router.Group(func(router chi.Router) {
		router.Use(handler.requireSession)
		router.With(handler.requireCSRF).Post(
			"/api/operator-links/{namespace}",
			operator.issue,
		)
	})
}

// registerAccessLinkRoutes mounts the administrator API that mints access
// links. It belongs to the console only.
func registerAccessLinkRoutes(router chi.Router, handler authHandler) {
	if handler.config.Grants == nil {
		return
	}
	portal := portalHandler{auth: handler}
	router.Group(func(router chi.Router) {
		router.Use(handler.requireSession)
		router.With(handler.requireCSRF).Post(
			"/api/workspaces/{namespace}/{name}/access-link",
			portal.issue,
		)
		router.With(handler.requireCSRF).Post(
			"/api/workspaces/access-links",
			portal.issueBatch,
		)
	})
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

// DesktopSessionLister exposes the occupancy view to the console. It returns
// nil rather than a typed nil interface when no registry is configured, so the
// handler's nil check behaves.
func (config Config) DesktopSessionLister() DesktopSessionLister {
	lister, ok := config.DesktopSessions.(DesktopSessionLister)
	if !ok || config.DesktopSessions == nil {
		return nil
	}
	return lister
}

// DesktopSessionRecorder exposes the idle-time bookkeeping, on the same terms as
// the other optional views: nil when the workspace service cannot record it, so
// the proxy skips the write instead of failing a disconnect over it.
func (config Config) DesktopSessionRecorder() DesktopSessionRecorder {
	recorder, ok := config.Workspaces.(DesktopSessionRecorder)
	if !ok || config.Workspaces == nil {
		return nil
	}
	return recorder
}

// DesktopSessionReleaser exposes the operator's seat override, on the same
// terms: nil when no registry is configured, so the handler can say so instead
// of appearing to succeed.
func (config Config) DesktopSessionReleaser() DesktopSessionReleaser {
	releaser, ok := config.DesktopSessions.(DesktopSessionReleaser)
	if !ok || config.DesktopSessions == nil {
		return nil
	}
	return releaser
}
