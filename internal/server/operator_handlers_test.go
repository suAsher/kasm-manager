package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"wellspiking.ai/platform/kasm-manager/internal/platform"
	"wellspiking.ai/platform/kasm-manager/internal/security"
)

const testOperatorKey = "operator-key-0123456789abcdef01234"

func operatorPortal(t *testing.T) (*httptest.Server, *security.OperatorManager, *security.GrantManager) {
	t.Helper()
	operators := security.NewOperatorManager([]byte(testOperatorKey), time.Hour, time.Now)
	grants := newGrantManager()
	service := &fakeWorkspaceService{
		list: []platform.WorkspaceSummary{
			{Namespace: "default", Name: "desk-1", Phase: "Running"},
		},
	}
	router := testAuthRouter(t, func(config *Config) {
		config.Operators = operators
		config.Grants = grants
		config.Routes = fakeRouteResolver{}
		config.Workspaces = service
		config.InsecureCookies = true
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server, operators, grants
}

func operatorToken(t *testing.T, operators *security.OperatorManager, namespace string) string {
	t.Helper()
	token, _, err := operators.New(namespace, "coordinator", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return token
}

func TestOperatorLinkOpensTheCoordinatorConsole(t *testing.T) {
	// Arrange
	server, operators, _ := operatorPortal(t)
	token := operatorToken(t, operators, "default")
	jar := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	// Act: redeem the link
	response, err := jar.Get(server.URL + OperatorPrefix + "/default?t=" + token)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	defer response.Body.Close()

	// Assert
	if response.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want 302", response.StatusCode)
	}
	var cookie *http.Cookie
	for _, candidate := range response.Cookies() {
		if candidate.Name == operatorCookieName {
			cookie = candidate
		}
	}
	if cookie == nil {
		t.Fatal("no operator cookie was issued")
	}
	if cookie.Path != OperatorPrefix+"/default/" {
		t.Fatalf("cookie Path = %q, want it scoped to the namespace", cookie.Path)
	}
	if !cookie.HttpOnly {
		t.Fatal("operator cookie must be HttpOnly")
	}
}

func TestOperatorTokenDoesNotCrossNamespaces(t *testing.T) {
	// Arrange: a coordinator for one room must not manage another.
	server, operators, _ := operatorPortal(t)
	token := operatorToken(t, operators, "team-a")

	request, _ := http.NewRequest(http.MethodGet, server.URL+OperatorPrefix+"/team-b/desktops", nil)
	request.AddCookie(&http.Cookie{Name: operatorCookieName, Value: token})

	// Act
	response, err := (&http.Client{}).Do(request)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	defer response.Body.Close()

	// Assert
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 for a different namespace", response.StatusCode)
	}
}

func TestDesktopGrantCannotManageDesktops(t *testing.T) {
	// Arrange: a desktop link authorises viewing one desktop. It must not be
	// usable to restart a whole namespace.
	server, _, grants := operatorPortal(t)
	token, _, err := grants.New("default", "desk-1", "user", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	request, _ := http.NewRequest(http.MethodGet, server.URL+OperatorPrefix+"/default/desktops", nil)
	request.AddCookie(&http.Cookie{Name: grantCookieName, Value: token})

	// Act
	response, err := (&http.Client{}).Do(request)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	defer response.Body.Close()

	// Assert
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: a desktop grant is not operator authority", response.StatusCode)
	}
}

func TestOperatorListingHidesCredentialsAndLinks(t *testing.T) {
	// Arrange: the coordinator sees occupancy, not a way into other people's
	// sessions.
	server, operators, _ := operatorPortal(t)
	token := operatorToken(t, operators, "default")
	request, _ := http.NewRequest(http.MethodGet, server.URL+OperatorPrefix+"/default/desktops", nil)
	request.AddCookie(&http.Cookie{Name: operatorCookieName, Value: token})

	// Act
	response, err := (&http.Client{}).Do(request)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)

	// Assert
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
	for _, forbidden := range []string{"password", "url", "credential", "token"} {
		if strings.Contains(strings.ToLower(string(body)), forbidden) {
			t.Fatalf("operator listing leaked %q: %s", forbidden, body)
		}
	}
	var payload struct {
		Data []operatorDesktop `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
}

func TestRestartRequiresTheRequestMarker(t *testing.T) {
	// Arrange: without this a cross-site form post could restart desktops,
	// since the operator cookie is sent on top-level navigations.
	server, operators, _ := operatorPortal(t)
	token := operatorToken(t, operators, "default")
	request, _ := http.NewRequest(
		http.MethodPost,
		server.URL+OperatorPrefix+"/default/desktops/desk-1/restart",
		nil,
	)
	request.AddCookie(&http.Cookie{Name: operatorCookieName, Value: token})

	// Act
	response, err := (&http.Client{}).Do(request)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	defer response.Body.Close()

	// Assert
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 without X-Requested-With", response.StatusCode)
	}
}

func TestExpiredOperatorLinkIsRefused(t *testing.T) {
	// Arrange
	expired := security.NewOperatorManager(
		[]byte(testOperatorKey),
		time.Hour,
		func() time.Time { return time.Now().Add(-2 * time.Hour) },
	)
	token, _, err := expired.New("default", "coordinator", time.Hour)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	server, _, _ := operatorPortal(t)
	request, _ := http.NewRequest(http.MethodGet, server.URL+OperatorPrefix+"/default/desktops", nil)
	request.AddCookie(&http.Cookie{Name: operatorCookieName, Value: token})

	// Act
	response, err := (&http.Client{}).Do(request)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	defer response.Body.Close()

	// Assert
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 for an expired link", response.StatusCode)
	}
}
