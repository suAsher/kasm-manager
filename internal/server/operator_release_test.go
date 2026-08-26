package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"wellspiking.ai/platform/kasm-manager/internal/platform"
	"wellspiking.ai/platform/kasm-manager/internal/security"
)

// operatorPortalWithSessions is operatorPortal plus a session registry, so the
// seat-release path has something to release.
func operatorPortalWithSessions(t *testing.T) (
	*httptest.Server,
	*security.OperatorManager,
	*stubSessionRegistry,
	*fakeWorkspaceService,
) {
	t.Helper()
	operators := security.NewOperatorManager([]byte(testOperatorKey), time.Hour, time.Now)
	registry := newStubSessionRegistry()
	service := &fakeWorkspaceService{
		list: []platform.WorkspaceSummary{
			{Namespace: "default", Name: "desk-1", Phase: "Running"},
		},
	}
	router := testAuthRouter(t, func(config *Config) {
		config.Operators = operators
		config.Grants = newGrantManager()
		config.Routes = fakeRouteResolver{}
		config.Workspaces = service
		config.DesktopSessions = registry
		config.InsecureCookies = true
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server, operators, registry, service
}

func operatorPost(
	t *testing.T,
	server *httptest.Server,
	token string,
	path string,
	marker bool,
) *http.Response {
	t.Helper()
	request, _ := http.NewRequest(http.MethodPost, server.URL+path, nil)
	request.AddCookie(&http.Cookie{Name: operatorCookieName, Value: token})
	if marker {
		request.Header.Set("X-Requested-With", "operator-console")
	}
	response, err := (&http.Client{}).Do(request)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	return response
}

func TestReleaseFreesTheSeatWithoutTouchingTheDesktop(t *testing.T) {
	// Arrange: the whole point of this action is that it is the lesser remedy —
	// the desktop keeps running with whatever the person had open on it.
	server, operators, registry, service := operatorPortalWithSessions(t)
	registry.holders["default/desk-1"] = "browser-that-went-away"
	token := operatorToken(t, operators, "default")

	// Act
	response := operatorPost(t, server, token, OperatorPrefix+"/default/desktops/desk-1/release", true)

	// Assert
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
	if held := registry.heldBy("default", "desk-1"); held != "" {
		t.Fatalf("seat still held by %q after release", held)
	}
	if service.action.Action != "" {
		t.Fatalf("release triggered a %q on the workspace; it must not restart anything", service.action.Action)
	}
}

func TestReleaseRequiresTheRequestMarker(t *testing.T) {
	// Arrange: same reasoning as restart. The operator cookie rides along on
	// top-level navigations, so a cross-site post must not be able to boot
	// somebody off a desktop.
	server, operators, registry, _ := operatorPortalWithSessions(t)
	registry.holders["default/desk-1"] = "browser-a"
	token := operatorToken(t, operators, "default")

	// Act
	response := operatorPost(t, server, token, OperatorPrefix+"/default/desktops/desk-1/release", false)

	// Assert
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 without X-Requested-With", response.StatusCode)
	}
	if held := registry.heldBy("default", "desk-1"); held != "browser-a" {
		t.Fatal("an unmarked request released the seat")
	}
}

func TestReleaseDoesNotCrossNamespaces(t *testing.T) {
	// Arrange
	server, operators, registry, _ := operatorPortalWithSessions(t)
	registry.holders["team-b/desk-1"] = "browser-a"
	token := operatorToken(t, operators, "team-a")

	// Act
	response := operatorPost(t, server, token, OperatorPrefix+"/team-b/desktops/desk-1/release", true)

	// Assert
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 for another namespace", response.StatusCode)
	}
	if held := registry.heldBy("team-b", "desk-1"); held != "browser-a" {
		t.Fatal("a coordinator for one room released a seat in another")
	}
}

func TestOperatorListingReportsWhenAStreamLastCarriedAnything(t *testing.T) {
	// Arrange: an operator deciding whether to take a seat back needs to know
	// the difference between a desktop somebody is reading quietly and one whose
	// browser is gone. Occupancy alone cannot tell them apart.
	quiet := time.Now().Add(-20 * time.Minute).UTC().Truncate(time.Second)
	server, operators, registry, _ := operatorPortalWithSessions(t)
	registry.holders["default/desk-1"] = "browser-a"
	registry.traffic["default/desk-1"] = quiet
	token := operatorToken(t, operators, "default")

	request, _ := http.NewRequest(http.MethodGet, server.URL+OperatorPrefix+"/default/desktops", nil)
	request.AddCookie(&http.Cookie{Name: operatorCookieName, Value: token})

	// Act
	response, err := (&http.Client{}).Do(request)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	defer response.Body.Close()

	var payload struct {
		Data []operatorDesktop `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatalf("decode: %v", err)
	}

	// Assert
	if len(payload.Data) != 1 {
		t.Fatalf("desktops = %d, want 1", len(payload.Data))
	}
	if !payload.Data[0].LastTrafficAt.Equal(quiet) {
		t.Fatalf("lastTrafficAt = %v, want %v", payload.Data[0].LastTrafficAt, quiet)
	}
}
