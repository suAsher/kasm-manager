package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"wellspiking.ai/platform/kasm-manager/internal/security"
)

func fakeConsoleAssets() fstest.MapFS {
	return fstest.MapFS{
		"index.html":      {Data: []byte("<html><body>console</body></html>")},
		"assets/index.js": {Data: []byte("console()")},
	}
}

func buildRouter(
	t *testing.T,
	build func(Config) (http.Handler, error),
	options ...func(*Config),
) http.Handler {
	t.Helper()
	passwordHash, err := security.HashPassword("correct-password")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	config := Config{
		AdminUsername: "admin",
		PasswordHash:  passwordHash,
		Sessions: security.NewSessionManager(
			[]byte("01234567890123456789012345678901"),
			15*time.Minute,
			8*time.Hour,
			time.Now,
		),
		CSRF:         security.NewCSRFManager([]byte("abcdefghijklmnopqrstuvwxyz123456")),
		LoginLimiter: security.NewLoginLimiter(5, 15*time.Minute, 15*time.Minute, time.Now),
	}
	for _, option := range options {
		option(&config)
	}
	router, err := build(config)
	if err != nil {
		t.Fatalf("build router: %v", err)
	}
	return router
}

// portalOnlyRouter builds the public listener the way cmd/main.go does when a
// separate console address is configured.
func portalOnlyRouter(t *testing.T) (http.Handler, *http.Handler) {
	t.Helper()
	recorded := &recordedUpstreamRequest{}
	route := startUpstreamWorkspace(t, recorded)

	var portal, console http.Handler
	options := func(config *Config) {
		config.Grants = newGrantManager()
		config.Routes = fakeRouteResolver{route: route}
		config.InsecureCookies = true
		config.StaticAssets = fakeConsoleAssets()
	}
	portal = buildRouter(t, NewPortalRouter, options)
	console = buildRouter(t, NewRouter, options)
	return portal, &console
}

// TestPortalRouterHidesTheConsole is the whole point of splitting the
// listeners: on the public entry point the console and the management API must
// not merely be protected, they must not exist.
func TestPortalRouterHidesTheConsole(t *testing.T) {
	portal, console := portalOnlyRouter(t)

	consoleOnlyPaths := []struct {
		path string
		// Routes behind the workspace/operations services are not registered
		// in this fixture, so only check the console for the ones that are.
		alsoOnConsole bool
	}{
		{path: "/", alsoOnConsole: true},
		{path: "/workspaces", alsoOnConsole: true},
		{path: "/assets/index.js", alsoOnConsole: true},
		{path: "/api/auth/session", alsoOnConsole: true},
		{path: "/api/workspaces"},
		{path: "/api/settings"},
		{path: "/api/cluster/capabilities"},
	}

	for _, test := range consoleOnlyPaths {
		t.Run(test.path, func(t *testing.T) {
			// Act
			recorder := httptest.NewRecorder()
			portal.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, test.path, nil))

			// Assert: a plain 404, never a login page or an auth challenge that
			// would tell an end user a console lives here.
			if recorder.Code != http.StatusNotFound {
				t.Fatalf("portal served %s with status %d, want 404", test.path, recorder.Code)
			}
			if strings.Contains(recorder.Body.String(), "<html") {
				t.Fatalf("portal served console markup on %s", test.path)
			}

			if !test.alsoOnConsole {
				return
			}
			consoleRecorder := httptest.NewRecorder()
			(*console).ServeHTTP(consoleRecorder, httptest.NewRequest(http.MethodGet, test.path, nil))
			if consoleRecorder.Code == http.StatusNotFound {
				t.Fatalf("console lost %s", test.path)
			}
		})
	}
}

// TestPortalRouterStillServesDesktops guards the other half: splitting the
// listeners must not break the thing end users actually need.
func TestPortalRouterStillServesDesktops(t *testing.T) {
	portal, _ := portalOnlyRouter(t)

	for _, path := range []string{
		"/healthz",
		"/readyz",
		"/desktop/test/brower-1/",
	} {
		recorder := httptest.NewRecorder()
		portal.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code == http.StatusNotFound {
			t.Fatalf("portal lost %s", path)
		}
	}
}

// TestPortalRouterRefusesToMintAccessLinks: minting links is an administrator
// action and must stay off the public listener even for an authenticated call.
func TestPortalRouterRefusesToMintAccessLinks(t *testing.T) {
	portal, _ := portalOnlyRouter(t)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/workspaces/test/brower-1/access-link",
		strings.NewReader("{}"),
	)
	portal.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 — link minting must not exist on the portal", recorder.Code)
	}
}
