package server

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/platform"
	"wellspiking.ai/platform/kasm-manager/internal/security"
)

const testGrantKey = "grant-key-0123456789abcdef0123456789"

type recordedUpstreamRequest struct {
	path          string
	authorization string
	cookie        string
}

type fakeRouteResolver struct {
	route platform.WorkspaceRoute
	err   error
}

func (resolver fakeRouteResolver) ResolveRoute(
	_ context.Context,
	namespace string,
	name string,
) (platform.WorkspaceRoute, error) {
	if resolver.err != nil {
		return platform.WorkspaceRoute{}, resolver.err
	}
	route := resolver.route
	route.Namespace = namespace
	route.Name = name
	return route, nil
}

func newGrantManager() *security.GrantManager {
	return security.NewGrantManager([]byte(testGrantKey), time.Hour, time.Now)
}

// startUpstreamWorkspace stands in for a KasmVNC container: HTTPS with a
// self-signed certificate, exactly what the proxy has to tolerate in-cluster.
func startUpstreamWorkspace(t *testing.T, recorded *recordedUpstreamRequest) platform.WorkspaceRoute {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(
		func(writer http.ResponseWriter, request *http.Request) {
			recorded.path = request.URL.Path
			recorded.authorization = request.Header.Get("Authorization")
			recorded.cookie = request.Header.Get("Cookie")
			fmt.Fprint(writer, "kasmvnc")
		},
	))
	t.Cleanup(server.Close)
	return workspaceRouteFor(t, server.URL)
}

func workspaceRouteFor(t *testing.T, rawURL string) platform.WorkspaceRoute {
	t.Helper()
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}
	host, port, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		t.Fatalf("SplitHostPort() error = %v", err)
	}
	var portNumber int32
	if _, err := fmt.Sscan(port, &portNumber); err != nil {
		t.Fatalf("parse port: %v", err)
	}
	return platform.WorkspaceRoute{
		Host:     host,
		Port:     portNumber,
		Username: "kasm_user",
		Password: "s3cret",
	}
}

func portalRouter(t *testing.T, resolver WorkspaceRouteResolver) (http.Handler, *security.GrantManager) {
	t.Helper()
	grants := newGrantManager()
	router := testAuthRouter(t, func(config *Config) {
		config.Grants = grants
		config.Routes = resolver
		config.InsecureCookies = true
	})
	return router, grants
}

func grantCookie(t *testing.T, grants *security.GrantManager, namespace, name string) *http.Cookie {
	t.Helper()
	token, _, err := grants.New(namespace, name, "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return &http.Cookie{Name: grantCookieName, Value: token}
}

func TestProxyStripsThePrefixAndInjectsWorkspaceCredentials(t *testing.T) {
	// Arrange
	recorded := &recordedUpstreamRequest{}
	route := startUpstreamWorkspace(t, recorded)
	router, grants := portalRouter(t, fakeRouteResolver{route: route})

	request := httptest.NewRequest(http.MethodGet, "/desktop/test/brower-1/vnc.html?autoconnect=1", nil)
	request.AddCookie(grantCookie(t, grants, "test", "brower-1"))
	// A client-supplied Authorization header must never reach the workspace.
	request.Header.Set("Authorization", "Basic attacker")
	recorder := httptest.NewRecorder()

	// Act
	router.ServeHTTP(recorder, request)

	// Assert
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if recorded.path != "/vnc.html" {
		t.Fatalf("upstream path = %q, want /vnc.html", recorded.path)
	}
	wantAuthorization := basicAuthorization("kasm_user", "s3cret")
	if recorded.authorization != wantAuthorization {
		t.Fatalf("upstream authorization = %q, want the injected credentials", recorded.authorization)
	}
	if recorded.cookie != "" {
		t.Fatalf("portal cookies leaked upstream: %q", recorded.cookie)
	}
}

func TestProxyRedirectsToATrailingSlash(t *testing.T) {
	// Arrange
	recorded := &recordedUpstreamRequest{}
	route := startUpstreamWorkspace(t, recorded)
	router, grants := portalRouter(t, fakeRouteResolver{route: route})

	request := httptest.NewRequest(http.MethodGet, "/desktop/test/brower-1", nil)
	request.AddCookie(grantCookie(t, grants, "test", "brower-1"))
	recorder := httptest.NewRecorder()

	// Act
	router.ServeHTTP(recorder, request)

	// Assert
	if recorder.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", recorder.Code)
	}
	want := "/desktop/test/brower-1/?path=desktop/test/brower-1/websockify"
	if location := recorder.Header().Get("Location"); location != want {
		t.Fatalf("location = %q, want %q", location, want)
	}
}

func TestProxyRejectsRequestsWithoutAnAuthorisedGrant(t *testing.T) {
	// Arrange
	recorded := &recordedUpstreamRequest{}
	route := startUpstreamWorkspace(t, recorded)
	router, grants := portalRouter(t, fakeRouteResolver{route: route})

	tests := []struct {
		name   string
		cookie *http.Cookie
	}{
		{name: "no grant at all", cookie: nil},
		{
			name:   "grant for another workspace",
			cookie: grantCookie(t, grants, "test", "brower-2"),
		},
		{
			name:   "grant for another namespace",
			cookie: grantCookie(t, grants, "prod", "brower-1"),
		},
		{
			name:   "forged grant",
			cookie: &http.Cookie{Name: grantCookieName, Value: "not.a.token"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/desktop/test/brower-1/", nil)
			if test.cookie != nil {
				request.AddCookie(test.cookie)
			}
			recorder := httptest.NewRecorder()

			// Act
			router.ServeHTTP(recorder, request)

			// Assert
			if recorder.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", recorder.Code)
			}
		})
	}
}

func TestProxyReportsStoppedWorkspacesPlainly(t *testing.T) {
	// Arrange
	resolver := fakeRouteResolver{
		err: fmt.Errorf("%w: workspace is stopped", platform.ErrInvalid),
	}
	router, grants := portalRouter(t, resolver)

	request := httptest.NewRequest(
		http.MethodGet,
		"/desktop/test/brower-1/?path=desktop/test/brower-1/websockify",
		nil,
	)
	request.AddCookie(grantCookie(t, grants, "test", "brower-1"))
	recorder := httptest.NewRecorder()

	// Act
	router.ServeHTTP(recorder, request)

	// Assert
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "WORKSPACE_UNAVAILABLE") {
		t.Fatalf("body = %s", recorder.Body.String())
	}
}

func TestProxyReturnsNotFoundForUnknownWorkspaces(t *testing.T) {
	// Arrange
	router, grants := portalRouter(t, fakeRouteResolver{err: platform.ErrNotFound})

	request := httptest.NewRequest(
		http.MethodGet,
		"/desktop/test/ghost/?path=desktop/test/ghost/websockify",
		nil,
	)
	request.AddCookie(grantCookie(t, grants, "test", "ghost"))
	recorder := httptest.NewRecorder()

	// Act
	router.ServeHTTP(recorder, request)

	// Assert
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
}

// TestProxyForwardsWebSocketUpgrades exercises the path that carries the actual
// desktop stream. It needs a real listener because the upgrade is completed by
// hijacking the connection.
func TestProxyForwardsWebSocketUpgrades(t *testing.T) {
	// Arrange
	upstream := httptest.NewTLSServer(http.HandlerFunc(
		func(writer http.ResponseWriter, request *http.Request) {
			if request.URL.Path != "/websockify" {
				t.Errorf("upstream path = %q, want /websockify", request.URL.Path)
			}
			connection, buffered, err := http.NewResponseController(writer).Hijack()
			if err != nil {
				t.Errorf("upstream Hijack() error = %v", err)
				return
			}
			defer connection.Close()
			_, _ = buffered.WriteString(
				"HTTP/1.1 101 Switching Protocols\r\n" +
					"Upgrade: websocket\r\nConnection: Upgrade\r\n\r\n",
			)
			_, _ = buffered.WriteString("frame-from-desktop")
			_ = buffered.Flush()
		},
	))
	defer upstream.Close()

	router, grants := portalRouter(t, fakeRouteResolver{route: workspaceRouteFor(t, upstream.URL)})
	portal := httptest.NewServer(router)
	defer portal.Close()

	token, _, err := grants.New("test", "brower-1", "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	// Act
	connection, err := net.Dial("tcp", strings.TrimPrefix(portal.URL, "http://"))
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer connection.Close()
	_, _ = fmt.Fprintf(
		connection,
		"GET /desktop/test/brower-1/websockify HTTP/1.1\r\nHost: portal\r\n"+
			"Upgrade: websocket\r\nConnection: Upgrade\r\nCookie: %s=%s\r\n\r\n",
		grantCookieName,
		token,
	)
	_ = connection.SetReadDeadline(time.Now().Add(5 * time.Second))
	reader := bufio.NewReader(connection)
	response, err := http.ReadResponse(reader, nil)

	// Assert
	if err != nil {
		t.Fatalf("ReadResponse() error = %v", err)
	}
	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want 101", response.StatusCode)
	}
	payload := make([]byte, len("frame-from-desktop"))
	if _, err := io.ReadFull(reader, payload); err != nil && !errors.Is(err, io.EOF) {
		t.Fatalf("reading the tunnelled frame: %v", err)
	}
	if string(payload) != "frame-from-desktop" {
		t.Fatalf("tunnelled payload = %q", payload)
	}
}

func TestRedeemIssuesAWorkspaceScopedCookie(t *testing.T) {
	// Arrange
	recorded := &recordedUpstreamRequest{}
	route := startUpstreamWorkspace(t, recorded)
	router, grants := portalRouter(t, fakeRouteResolver{route: route})
	token, _, err := grants.New("test", "brower-1", "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	request := httptest.NewRequest(
		http.MethodGet,
		kasmv1alpha1.PortalAccessPrefix+"/test/brower-1?t="+url.QueryEscape(token),
		nil,
	)
	recorder := httptest.NewRecorder()

	// Act
	router.ServeHTTP(recorder, request)

	// Assert
	if recorder.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", recorder.Code)
	}
	want := "/desktop/test/brower-1/?path=desktop/test/brower-1/websockify"
	if location := recorder.Header().Get("Location"); location != want {
		t.Fatalf("location = %q, want %q", location, want)
	}
	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %#v", cookies)
	}
	if cookies[0].Path != "/desktop/test/brower-1/" {
		t.Fatalf("cookie path = %q, want the workspace scope", cookies[0].Path)
	}
	if !cookies[0].HttpOnly {
		t.Fatal("grant cookie must be HttpOnly")
	}
}

func TestRedeemRejectsALinkForAnotherWorkspace(t *testing.T) {
	// Arrange
	recorded := &recordedUpstreamRequest{}
	route := startUpstreamWorkspace(t, recorded)
	router, grants := portalRouter(t, fakeRouteResolver{route: route})
	token, _, err := grants.New("test", "brower-2", "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	request := httptest.NewRequest(
		http.MethodGet,
		kasmv1alpha1.PortalAccessPrefix+"/test/brower-1?t="+url.QueryEscape(token),
		nil,
	)
	recorder := httptest.NewRecorder()

	// Act
	router.ServeHTTP(recorder, request)

	// Assert
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", recorder.Code)
	}
	if len(recorder.Result().Cookies()) != 0 {
		t.Fatal("a rejected link must not set a grant cookie")
	}
}

func TestPortalRoutesStayOffWhenNotConfigured(t *testing.T) {
	// Arrange
	router := testAuthRouter(t)

	request := httptest.NewRequest(http.MethodGet, "/desktop/test/brower-1/", nil)
	recorder := httptest.NewRecorder()

	// Act
	router.ServeHTTP(recorder, request)

	// Assert
	if recorder.Code == http.StatusForbidden {
		t.Fatal("portal routes were registered without a grant manager")
	}
}

// TestProxyForwardsWebSocketOverTLS guards against re-enabling HTTP/2 on the
// portal listener. HTTP/2 forbids "Connection: Upgrade", so a browser that
// negotiates h2 can never open the desktop stream. Go turns h2 on by default
// for TLS servers, which is exactly how this broke in production once.
func TestProxyForwardsWebSocketOverTLS(t *testing.T) {
	// Arrange
	upstream := httptest.NewTLSServer(http.HandlerFunc(
		func(writer http.ResponseWriter, request *http.Request) {
			connection, buffered, err := http.NewResponseController(writer).Hijack()
			if err != nil {
				t.Errorf("upstream Hijack() error = %v", err)
				return
			}
			defer connection.Close()
			_, _ = buffered.WriteString(
				"HTTP/1.1 101 Switching Protocols\r\n" +
					"Upgrade: websocket\r\nConnection: Upgrade\r\n" +
					"Sec-WebSocket-Protocol: binary\r\n\r\n",
			)
			_ = buffered.Flush()
		},
	))
	defer upstream.Close()

	router, grants := portalRouter(t, fakeRouteResolver{route: workspaceRouteFor(t, upstream.URL)})
	portal := httptest.NewUnstartedServer(router)
	DisableHTTP2(portal.Config)
	portal.StartTLS()
	defer portal.Close()

	token, _, err := grants.New("test", "brower-1", "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	// Act: a client that would happily speak h2 if the server offered it.
	client := portal.Client()
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("unexpected transport %T", client.Transport)
	}
	transport.ForceAttemptHTTP2 = true
	request, err := http.NewRequest(
		http.MethodGet,
		portal.URL+"/desktop/test/brower-1/websockify",
		nil,
	)
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	for name, value := range map[string]string{
		"Connection":             "Upgrade",
		"Upgrade":                "websocket",
		"Sec-WebSocket-Version":  "13",
		"Sec-WebSocket-Protocol": "binary",
		"Sec-WebSocket-Key":      "dGhlIHNhbXBsZSBub25jZQ==",
	} {
		request.Header.Set(name, value)
	}
	request.AddCookie(&http.Cookie{Name: grantCookieName, Value: token})
	response, err := client.Do(request)

	// Assert
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf(
			"status = %d over %s, want 101 - HTTP/2 breaks the WebSocket upgrade",
			response.StatusCode,
			response.Proto,
		)
	}
	if response.Proto != "HTTP/1.1" {
		t.Fatalf("negotiated %s, want HTTP/1.1", response.Proto)
	}
}

func TestDisableHTTP2ClearsTheProtocolTable(t *testing.T) {
	// Arrange
	server := &http.Server{}

	// Act
	DisableHTTP2(server)

	// Assert: a non-nil empty table is what stops net/http from installing h2.
	if server.TLSNextProto == nil {
		t.Fatal("TLSNextProto is nil, which lets net/http enable HTTP/2")
	}
	if len(server.TLSNextProto) != 0 {
		t.Fatalf("TLSNextProto = %v, want empty", server.TLSNextProto)
	}
}

// TestProxyCanonicalisesABookmarkedDesktopURL covers the URL an operator copies
// out of the console: it already has the trailing slash but not the query the
// KasmVNC client needs, so without a redirect the page loads and then sits
// there unable to open its WebSocket.
func TestProxyCanonicalisesABookmarkedDesktopURL(t *testing.T) {
	// Arrange
	recorded := &recordedUpstreamRequest{}
	route := startUpstreamWorkspace(t, recorded)
	router, grants := portalRouter(t, fakeRouteResolver{route: route})

	request := httptest.NewRequest(http.MethodGet, "/desktop/test/brower-1/", nil)
	request.AddCookie(grantCookie(t, grants, "test", "brower-1"))
	recorder := httptest.NewRecorder()

	// Act
	router.ServeHTTP(recorder, request)

	// Assert
	if recorder.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", recorder.Code)
	}
	want := "/desktop/test/brower-1/?path=desktop/test/brower-1/websockify"
	if location := recorder.Header().Get("Location"); location != want {
		t.Fatalf("location = %q, want %q", location, want)
	}
}

// TestProxyServesTheSessionOnceCanonical makes sure the redirect above does not
// loop: with the query present the request must be proxied, not redirected.
func TestProxyServesTheSessionOnceCanonical(t *testing.T) {
	// Arrange
	recorded := &recordedUpstreamRequest{}
	route := startUpstreamWorkspace(t, recorded)
	router, grants := portalRouter(t, fakeRouteResolver{route: route})

	request := httptest.NewRequest(
		http.MethodGet,
		"/desktop/test/brower-1/?path=desktop/test/brower-1/websockify",
		nil,
	)
	request.AddCookie(grantCookie(t, grants, "test", "brower-1"))
	recorder := httptest.NewRecorder()

	// Act
	router.ServeHTTP(recorder, request)

	// Assert
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (redirect loop?)", recorder.Code)
	}
	if recorded.path != "/" {
		t.Fatalf("upstream path = %q, want /", recorded.path)
	}
}

// TestProxyNeverSendsEndUsersToTheConsole: a desktop link belongs to an end
// user, so an expired one must show a neutral notice, never the administrator
// console and never a raw error body.
func TestProxyNeverSendsEndUsersToTheConsole(t *testing.T) {
	recorded := &recordedUpstreamRequest{}
	route := startUpstreamWorkspace(t, recorded)
	router, _ := portalRouter(t, fakeRouteResolver{route: route})

	tests := []struct {
		name       string
		headers    map[string]string
		wantStatus int
		wantHTML   bool
	}{
		{
			name:       "top-level navigation",
			headers:    map[string]string{"Sec-Fetch-Mode": "navigate"},
			wantStatus: http.StatusForbidden,
			wantHTML:   true,
		},
		{
			name:       "plain browser Accept header",
			headers:    map[string]string{"Accept": "text/html,application/xhtml+xml"},
			wantStatus: http.StatusForbidden,
			wantHTML:   true,
		},
		{
			name: "sub-resource must still get a clean error",
			headers: map[string]string{
				"Sec-Fetch-Mode": "no-cors",
				"Sec-Fetch-Dest": "script",
				"Accept":         "*/*",
			},
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "api client",
			headers:    map[string]string{"Accept": "application/json"},
			wantStatus: http.StatusForbidden,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Arrange
			request := httptest.NewRequest(http.MethodGet, "/desktop/test/brower-1/", nil)
			for name, value := range test.headers {
				request.Header.Set(name, value)
			}
			recorder := httptest.NewRecorder()

			// Act
			router.ServeHTTP(recorder, request)

			// Assert
			if recorder.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d", recorder.Code, test.wantStatus)
			}
			if recorder.Header().Get("Location") != "" {
				t.Fatalf("an end user must never be redirected to the console")
			}
			body := recorder.Body.String()
			if test.wantHTML {
				// Either refusal notice is acceptable here — which one appears
				// depends on whether a grant cookie was presented, and is
				// covered by its own test. What this test guards is that an end
				// user is never pointed at the administrator console.
				if !strings.Contains(body, "访问已过期") &&
					!strings.Contains(body, "需要用访问链接打开") {
					t.Fatalf("body = %q, want a refusal notice for the end user", body)
				}
				if strings.Contains(body, "登录") || strings.Contains(body, "href") {
					t.Fatalf("the notice must not point at the console: %q", body)
				}
				return
			}
			if !strings.Contains(body, "FORBIDDEN") {
				t.Fatalf("body = %q, want a JSON error", body)
			}
		})
	}
}

// TestProxyKeepsTheAdminSessionAlive: desktop traffic never touches the console
// API, so without sliding the session an operator is logged out mid-session by
// the idle timeout.
func TestProxyKeepsTheAdminSessionAlive(t *testing.T) {
	// Arrange
	recorded := &recordedUpstreamRequest{}
	route := startUpstreamWorkspace(t, recorded)
	// Secure cookie names here: loginAndCSRF drives the real login flow.
	router := testAuthRouter(t, func(config *Config) {
		config.Grants = newGrantManager()
		config.Routes = fakeRouteResolver{route: route}
	})
	sessionCookie, _, _ := loginAndCSRF(t, router)

	request := httptest.NewRequest(
		http.MethodGet,
		"/desktop/test/brower-1/?path=desktop/test/brower-1/websockify",
		nil,
	)
	request.AddCookie(sessionCookie)
	recorder := httptest.NewRecorder()

	// Act
	router.ServeHTTP(recorder, request)

	// Assert
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	var refreshed bool
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == SessionCookieName && cookie.Value != "" {
			refreshed = true
		}
	}
	if !refreshed {
		t.Fatal("the administrator session was not refreshed on desktop traffic")
	}
}

// TestProxySlidesAGrantInUse: without renewal an access link is a hard deadline
// and every user needs a fresh one on a fixed schedule, which does not scale to
// a hundred desks. A grant past its half-life is re-issued while the desktop is
// being used.
func TestProxySlidesAGrantInUse(t *testing.T) {
	recorded := &recordedUpstreamRequest{}
	route := startUpstreamWorkspace(t, recorded)

	clock := time.Date(2026, 8, 14, 10, 0, 0, 0, time.UTC)
	grants := security.NewGrantManager(
		[]byte(testGrantKey),
		time.Hour,
		func() time.Time { return clock },
	)
	router := testAuthRouter(t, func(config *Config) {
		config.Grants = grants
		config.Routes = fakeRouteResolver{route: route}
		config.InsecureCookies = true
	})

	token, _, err := grants.New("test", "brower-1", "tester", time.Hour)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	tests := []struct {
		name        string
		elapsed     time.Duration
		wantRenewal bool
	}{
		{name: "fresh grant is left alone", elapsed: 5 * time.Minute},
		{name: "past half-life is renewed", elapsed: 40 * time.Minute, wantRenewal: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Arrange
			clock = time.Date(2026, 8, 14, 10, 0, 0, 0, time.UTC).Add(test.elapsed)
			request := httptest.NewRequest(
				http.MethodGet,
				"/desktop/test/brower-1/?path=desktop/test/brower-1/websockify",
				nil,
			)
			request.AddCookie(&http.Cookie{Name: grantCookieName, Value: token})
			recorder := httptest.NewRecorder()

			// Act
			router.ServeHTTP(recorder, request)

			// Assert
			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", recorder.Code)
			}
			var renewed *http.Cookie
			for _, cookie := range recorder.Result().Cookies() {
				if cookie.Name == grantCookieName {
					renewed = cookie
				}
			}
			if test.wantRenewal {
				if renewed == nil {
					t.Fatal("grant was not renewed while the desktop was in use")
				}
				if renewed.Value == token {
					t.Fatal("renewal reissued the same token")
				}
				if renewed.Path != "/desktop/test/brower-1/" {
					t.Fatalf("renewed cookie path = %q, want the workspace scope", renewed.Path)
				}
				claims, err := grants.Verify(renewed.Value)
				if err != nil {
					t.Fatalf("renewed grant does not verify: %v", err)
				}
				if !claims.Authorizes("test", "brower-1") {
					t.Fatal("renewal widened or lost the workspace scope")
				}
			} else if renewed != nil {
				t.Fatal("a fresh grant must not be re-signed on every request")
			}
		})
	}
}
