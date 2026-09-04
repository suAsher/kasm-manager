package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"wellspiking.ai/platform/kasm-manager/internal/platform"
	"wellspiking.ai/platform/kasm-manager/internal/security"
)

// stubSessionRegistry is an in-memory stand-in for the Lease-backed registry.
// The lease semantics themselves are covered in internal/platform; what matters
// here is that the proxy consults the registry at the right moments.
type stubSessionRegistry struct {
	mutex           sync.Mutex
	holders         map[string]string
	claims          int
	releases        int
	forcedReleases  int
	trafficRenewals int
	ttl             time.Duration
	traffic         map[string]time.Time
	lastClientIP    string
	failWith        error
}

func newStubSessionRegistry() *stubSessionRegistry {
	return &stubSessionRegistry{
		holders: map[string]string{},
		traffic: map[string]time.Time{},
	}
}

func (registry *stubSessionRegistry) Claim(
	_ context.Context,
	namespace, name, holder, clientIP string,
) (platform.DesktopSession, bool, error) {
	registry.lastClientIP = clientIP
	registry.mutex.Lock()
	defer registry.mutex.Unlock()
	registry.claims++
	if registry.failWith != nil {
		return platform.DesktopSession{}, false, registry.failWith
	}
	key := namespace + "/" + name
	current, taken := registry.holders[key]
	if taken && current != holder {
		return platform.DesktopSession{
			Namespace: namespace,
			Name:      name,
			Holder:    current,
			RenewedAt: time.Now().UTC(),
		}, false, nil
	}
	registry.holders[key] = holder
	return platform.DesktopSession{
		Namespace: namespace,
		Name:      name,
		Holder:    holder,
		RenewedAt: time.Now().UTC(),
	}, true, nil
}

func (registry *stubSessionRegistry) Peek(
	_ context.Context,
	namespace, name string,
) (platform.DesktopSession, bool, error) {
	registry.mutex.Lock()
	defer registry.mutex.Unlock()
	if registry.failWith != nil {
		return platform.DesktopSession{}, false, registry.failWith
	}
	holder, taken := registry.holders[namespace+"/"+name]
	if !taken {
		return platform.DesktopSession{}, false, nil
	}
	return platform.DesktopSession{
		Namespace: namespace,
		Name:      name,
		Holder:    holder,
		RenewedAt: time.Now().UTC(),
	}, true, nil
}

func (registry *stubSessionRegistry) Renew(
	_ context.Context,
	namespace, name, holder string,
	sawTraffic bool,
) (bool, error) {
	registry.mutex.Lock()
	defer registry.mutex.Unlock()
	if sawTraffic {
		registry.trafficRenewals++
	}
	return registry.holders[namespace+"/"+name] == holder, nil
}

func (registry *stubSessionRegistry) Release(
	_ context.Context,
	namespace, name, holder string,
) error {
	registry.mutex.Lock()
	defer registry.mutex.Unlock()
	registry.releases++
	key := namespace + "/" + name
	if registry.holders[key] == holder {
		delete(registry.holders, key)
	}
	return nil
}

// TTL drives the heartbeat interval. Tests that exercise the heartbeat set a
// short one so a behaviour measured in heartbeats does not take minutes.
func (registry *stubSessionRegistry) TTL() time.Duration {
	if registry.ttl > 0 {
		return registry.ttl
	}
	return 90 * time.Second
}

func (registry *stubSessionRegistry) List(
	_ context.Context,
) (map[string]platform.DesktopSession, error) {
	registry.mutex.Lock()
	defer registry.mutex.Unlock()
	live := map[string]platform.DesktopSession{}
	for key, holder := range registry.holders {
		live[key] = platform.DesktopSession{
			Holder:        holder,
			RenewedAt:     time.Now().UTC(),
			LastTrafficAt: registry.traffic[key],
		}
	}
	return live, nil
}

func (registry *stubSessionRegistry) ReleaseAny(
	_ context.Context,
	namespace, name string,
) error {
	registry.mutex.Lock()
	defer registry.mutex.Unlock()
	if registry.failWith != nil {
		return registry.failWith
	}
	registry.forcedReleases++
	delete(registry.holders, namespace+"/"+name)
	return nil
}

func (registry *stubSessionRegistry) heldBy(namespace, name string) string {
	registry.mutex.Lock()
	defer registry.mutex.Unlock()
	return registry.holders[namespace+"/"+name]
}

func (registry *stubSessionRegistry) clientIP() string {
	registry.mutex.Lock()
	defer registry.mutex.Unlock()
	return registry.lastClientIP
}

func (registry *stubSessionRegistry) claimCount() int {
	registry.mutex.Lock()
	defer registry.mutex.Unlock()
	return registry.claims
}

func exclusivePortal(
	t *testing.T,
	resolver WorkspaceRouteResolver,
	registry DesktopSessionRegistry,
) (*httptest.Server, *security.GrantManager) {
	t.Helper()
	grants := newGrantManager()
	router := testAuthRouter(t, func(config *Config) {
		config.Grants = grants
		config.Routes = resolver
		config.DesktopSessions = registry
		config.InsecureCookies = true
	})
	portal := httptest.NewServer(router)
	t.Cleanup(portal.Close)
	return portal, grants
}

// upstreamHoldingWebSocket accepts an upgrade and blocks until released, which
// is how a real desktop stream behaves.
func upstreamHoldingWebSocket(t *testing.T, hold <-chan struct{}) platform.WorkspaceRoute {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(
		func(writer http.ResponseWriter, _ *http.Request) {
			connection, buffered, err := http.NewResponseController(writer).Hijack()
			if err != nil {
				return
			}
			defer connection.Close()
			_, _ = buffered.WriteString(
				"HTTP/1.1 101 Switching Protocols\r\n" +
					"Upgrade: websocket\r\nConnection: Upgrade\r\n\r\n",
			)
			_ = buffered.Flush()
			<-hold
		},
	))
	t.Cleanup(server.Close)
	return workspaceRouteFor(t, server.URL)
}

// openDesktopStream performs the WebSocket upgrade the KasmVNC client makes and
// returns the raw connection plus the status line.
func openDesktopStream(
	t *testing.T,
	portal *httptest.Server,
	grantToken string,
	holderCookie string,
) (net.Conn, string) {
	t.Helper()
	connection, err := net.Dial("tcp", strings.TrimPrefix(portal.URL, "http://"))
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	cookies := grantCookieName + "=" + grantToken
	if holderCookie != "" {
		cookies += "; " + desktopHolderCookieName + "=" + holderCookie
	}
	_, _ = fmt.Fprintf(
		connection,
		"GET /desktop/test/desk-1/websockify HTTP/1.1\r\nHost: portal\r\n"+
			"Upgrade: websocket\r\nConnection: Upgrade\r\n"+
			"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n"+
			"Cookie: %s\r\n\r\n",
		cookies,
	)
	// Generous: one case here deliberately stalls the registry, and the point of
	// that test is that the stream still arrives once the claim gives up.
	_ = connection.SetReadDeadline(time.Now().Add(desktopClaimTimeout + 10*time.Second))
	buffer := make([]byte, 256)
	read, err := connection.Read(buffer)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return connection, string(buffer[:read])
}

func TestDesktopPageIssuesAHolderCookie(t *testing.T) {
	// Arrange: the cookie must be set on the page load, because the WebSocket
	// upgrade that claims the seat cannot carry a Set-Cookie of its own.
	recorded := &recordedUpstreamRequest{}
	registry := newStubSessionRegistry()
	portal, grants := exclusivePortal(t, fakeRouteResolver{route: startUpstreamWorkspace(t, recorded)}, registry)
	token, _, err := grants.New("test", "desk-1", "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	// Act
	request, _ := http.NewRequest(http.MethodGet, portal.URL+"/desktop/test/desk-1/?path=x", nil)
	request.AddCookie(&http.Cookie{Name: grantCookieName, Value: token})
	response, err := (&http.Client{}).Do(request)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	defer response.Body.Close()

	// Assert
	var holder *http.Cookie
	for _, cookie := range response.Cookies() {
		if cookie.Name == desktopHolderCookieName {
			holder = cookie
		}
	}
	if holder == nil || holder.Value == "" {
		t.Fatal("desktop page did not issue a holder cookie")
	}
	if holder.Path != "/desktop/test/desk-1/" {
		t.Fatalf("holder cookie Path = %q, want the workspace prefix", holder.Path)
	}
	if !holder.HttpOnly {
		t.Fatal("holder cookie must be HttpOnly")
	}
	if registry.claimCount() != 0 {
		t.Fatalf("page load claimed a seat (%d claims); only the stream should", registry.claimCount())
	}
}

func TestSecondBrowserIsTurnedAwayWhileTheDesktopIsHeld(t *testing.T) {
	// Arrange
	hold := make(chan struct{})
	defer close(hold)
	registry := newStubSessionRegistry()
	portal, grants := exclusivePortal(t, fakeRouteResolver{route: upstreamHoldingWebSocket(t, hold)}, registry)
	token, _, err := grants.New("test", "desk-1", "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	first, status := openDesktopStream(t, portal, token, "browser-a")
	defer first.Close()
	if !strings.Contains(status, "101") {
		t.Fatalf("first stream status = %q, want 101", firstLine(status))
	}

	// Act: a different browser, same link
	second, secondStatus := openDesktopStream(t, portal, token, "browser-b")
	defer second.Close()

	// Assert
	if !strings.Contains(secondStatus, "409") {
		t.Fatalf("second stream status = %q, want 409 Conflict", firstLine(secondStatus))
	}
	if registry.heldBy("test", "desk-1") != "browser-a" {
		t.Fatalf("holder = %q, want the incumbent browser-a", registry.heldBy("test", "desk-1"))
	}
}

func TestTheSameBrowserReconnectsToItsOwnDesktop(t *testing.T) {
	// Arrange: a refresh must not lock somebody out of their own desktop.
	hold := make(chan struct{})
	defer close(hold)
	registry := newStubSessionRegistry()
	portal, grants := exclusivePortal(t, fakeRouteResolver{route: upstreamHoldingWebSocket(t, hold)}, registry)
	token, _, err := grants.New("test", "desk-1", "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	first, _ := openDesktopStream(t, portal, token, "browser-a")
	defer first.Close()

	// Act
	second, status := openDesktopStream(t, portal, token, "browser-a")
	defer second.Close()

	// Assert
	if !strings.Contains(status, "101") {
		t.Fatalf("reconnect status = %q, want 101", firstLine(status))
	}
}

func TestSeatIsReleasedWhenTheStreamEnds(t *testing.T) {
	// Arrange
	hold := make(chan struct{})
	registry := newStubSessionRegistry()
	portal, grants := exclusivePortal(t, fakeRouteResolver{route: upstreamHoldingWebSocket(t, hold)}, registry)
	token, _, err := grants.New("test", "desk-1", "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	stream, _ := openDesktopStream(t, portal, token, "browser-a")
	if registry.heldBy("test", "desk-1") != "browser-a" {
		t.Fatal("stream did not take the seat")
	}

	// Act: the desktop hangs up
	close(hold)
	_ = stream.Close()

	// Assert
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if registry.heldBy("test", "desk-1") == "" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("seat was never released after the stream ended")
}

func TestDesktopStaysReachableWhenTheRegistryFails(t *testing.T) {
	// Arrange: availability beats strict exclusivity. If the API server cannot
	// be reached, people must still get to their desktops.
	hold := make(chan struct{})
	defer close(hold)
	registry := newStubSessionRegistry()
	registry.failWith = fmt.Errorf("api server unreachable")
	portal, grants := exclusivePortal(t, fakeRouteResolver{route: upstreamHoldingWebSocket(t, hold)}, registry)
	token, _, err := grants.New("test", "desk-1", "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	// Act
	stream, status := openDesktopStream(t, portal, token, "browser-a")
	defer stream.Close()

	// Assert
	if !strings.Contains(status, "101") {
		t.Fatalf("status = %q, want the stream to be allowed through", firstLine(status))
	}
}

func firstLine(response string) string {
	if index := strings.Index(response, "\r\n"); index >= 0 {
		return response[:index]
	}
	return response
}

// blockingSessionRegistry never answers until its context is cancelled, which
// is how a cached client behaves when its informer cannot sync.
type blockingSessionRegistry struct{ stubSessionRegistry }

func (registry *blockingSessionRegistry) Claim(
	ctx context.Context,
	_, _, _, _ string,
) (platform.DesktopSession, bool, error) {
	<-ctx.Done()
	return platform.DesktopSession{}, false, ctx.Err()
}

func TestDesktopStreamIsNotHostageToTheRegistry(t *testing.T) {
	// Arrange: a registry that hangs must not hang the desktop. Shipping this
	// unbounded once wedged every desktop in the cluster — the claim blocked on
	// a cache that could never sync, and the stream blocked behind it.
	hold := make(chan struct{})
	defer close(hold)
	portal, grants := exclusivePortal(
		t,
		fakeRouteResolver{route: upstreamHoldingWebSocket(t, hold)},
		&blockingSessionRegistry{*newStubSessionRegistry()},
	)
	token, _, err := grants.New("test", "desk-1", "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	// Act
	started := time.Now()
	stream, status := openDesktopStream(t, portal, token, "browser-a")
	defer stream.Close()
	elapsed := time.Since(started)

	// Assert
	if !strings.Contains(status, "101") {
		t.Fatalf("status = %q, want the stream allowed through despite the stall", firstLine(status))
	}
	if elapsed > desktopClaimTimeout+2*time.Second {
		t.Fatalf("stream took %s to start, want it bounded by %s", elapsed, desktopClaimTimeout)
	}
}

// TestEndUsersNeverSeeRawErrors covers every way a desktop can fail to open.
// Whoever holds a desktop link cannot act on a JSON body, so each condition has
// to arrive as a readable page.
func TestEndUsersNeverSeeRawErrors(t *testing.T) {
	tests := []struct {
		name       string
		routeError error
		wantStatus int
		wantText   string
	}{
		{
			name:       "deleted workspace",
			routeError: platform.ErrNotFound,
			wantStatus: http.StatusNotFound,
			wantText:   "桌面不存在",
		},
		{
			name:       "workspace still starting",
			routeError: platform.ErrInvalid,
			wantStatus: http.StatusConflict,
			wantText:   "桌面正在启动",
		},
		{
			name:       "workspace unreachable",
			routeError: errors.New("dial tcp: connection refused"),
			wantStatus: http.StatusBadGateway,
			wantText:   "暂时无法连接桌面",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Arrange
			portal, grants := exclusivePortal(
				t,
				fakeRouteResolver{err: test.routeError},
				newStubSessionRegistry(),
			)
			token, _, err := grants.New("test", "desk-1", "tester", 0)
			if err != nil {
				t.Fatalf("New() error = %v", err)
			}
			request, _ := http.NewRequest(
				http.MethodGet,
				portal.URL+"/desktop/test/desk-1/?path=x",
				nil,
			)
			request.AddCookie(&http.Cookie{Name: grantCookieName, Value: token})
			// What a browser sends on a top-level navigation.
			request.Header.Set("Sec-Fetch-Mode", "navigate")
			request.Header.Set("Accept", "text/html")

			// Act
			response, err := (&http.Client{}).Do(request)
			if err != nil {
				t.Fatalf("Do() error = %v", err)
			}
			defer response.Body.Close()
			body, _ := io.ReadAll(response.Body)

			// Assert
			if response.StatusCode != test.wantStatus {
				t.Fatalf("status = %d, want %d", response.StatusCode, test.wantStatus)
			}
			if contentType := response.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "text/html") {
				t.Fatalf("Content-Type = %q, want HTML for a browser navigation", contentType)
			}
			if !strings.Contains(string(body), test.wantText) {
				t.Fatalf("page does not explain the problem, want %q", test.wantText)
			}
		})
	}
}

// TestUnauthorisedDesktopTellsPeopleWhichProblemTheyHave separates the two
// reasons a desktop URL refuses a browser. Conflating them cost real
// troubleshooting time: a forwarded /desktop/ address reported "access
// expired", which sent everyone looking at link lifetimes when the recipient
// had simply never been issued a link.
func TestUnauthorisedDesktopTellsPeopleWhichProblemTheyHave(t *testing.T) {
	tests := []struct {
		name     string
		cookie   *http.Cookie
		wantText string
	}{
		{
			name:     "no grant at all",
			wantText: "需要用访问链接打开",
		},
		{
			name:     "grant present but not valid",
			cookie:   &http.Cookie{Name: grantCookieName, Value: "expired-or-tampered"},
			wantText: "访问已过期",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Arrange
			portal, _ := exclusivePortal(
				t,
				fakeRouteResolver{},
				newStubSessionRegistry(),
			)
			request, _ := http.NewRequest(
				http.MethodGet,
				portal.URL+"/desktop/test/desk-1/?path=x",
				nil,
			)
			if test.cookie != nil {
				request.AddCookie(test.cookie)
			}
			request.Header.Set("Sec-Fetch-Mode", "navigate")
			request.Header.Set("Accept", "text/html")

			// Act
			response, err := (&http.Client{}).Do(request)
			if err != nil {
				t.Fatalf("Do() error = %v", err)
			}
			defer response.Body.Close()
			body, _ := io.ReadAll(response.Body)

			// Assert
			if response.StatusCode != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", response.StatusCode)
			}
			if !strings.Contains(string(body), test.wantText) {
				t.Fatalf("page does not say %q", test.wantText)
			}
		})
	}
}

// TestBusyDesktopIsExplainedOnThePage covers the reason this check moved off the
// WebSocket handshake. A browser does not expose a failed handshake's status to
// the page, so refusing there reaches the user as the VNC client's generic
// "cannot reach the server" — indistinguishable from the desktop being down.
func TestBusyDesktopIsExplainedOnThePage(t *testing.T) {
	// Arrange: somebody else already holds it
	registry := newStubSessionRegistry()
	hold := make(chan struct{})
	defer close(hold)
	portal, grants := exclusivePortal(t, fakeRouteResolver{route: upstreamHoldingWebSocket(t, hold)}, registry)
	incumbent, _ := openDesktopStream(t, portal, mustGrant(t, grants), "browser-a")
	defer incumbent.Close()

	request, _ := http.NewRequest(http.MethodGet, portal.URL+"/desktop/test/desk-1/?path=x", nil)
	request.AddCookie(&http.Cookie{Name: grantCookieName, Value: mustGrant(t, grants)})
	request.AddCookie(&http.Cookie{Name: desktopHolderCookieName, Value: "browser-b"})
	request.Header.Set("Sec-Fetch-Mode", "navigate")
	request.Header.Set("Accept", "text/html")

	// Act
	response, err := (&http.Client{}).Do(request)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)

	// Assert
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", response.StatusCode)
	}
	if !strings.Contains(string(body), "桌面正在使用中") {
		t.Fatalf("page does not explain the desktop is in use: %s", body)
	}
	// Reading occupancy must not have taken it from the incumbent.
	if registry.heldBy("test", "desk-1") != "browser-a" {
		t.Fatalf("holder = %q, want the incumbent browser-a", registry.heldBy("test", "desk-1"))
	}
}

func TestTheHolderSeesTheirOwnDesktopNotABusyPage(t *testing.T) {
	// Arrange: refreshing your own desktop must not tell you it is occupied.
	registry := newStubSessionRegistry()
	hold := make(chan struct{})
	defer close(hold)
	recorded := &recordedUpstreamRequest{}
	portal, grants := exclusivePortal(t, fakeRouteResolver{route: startUpstreamWorkspace(t, recorded)}, registry)
	token := mustGrant(t, grants)
	if _, _, err := registry.Claim(context.Background(), "test", "desk-1", "browser-a", ""); err != nil {
		t.Fatalf("Claim() error = %v", err)
	}

	request, _ := http.NewRequest(http.MethodGet, portal.URL+"/desktop/test/desk-1/?path=x", nil)
	request.AddCookie(&http.Cookie{Name: grantCookieName, Value: token})
	request.AddCookie(&http.Cookie{Name: desktopHolderCookieName, Value: "browser-a"})
	request.Header.Set("Sec-Fetch-Mode", "navigate")
	request.Header.Set("Accept", "text/html")

	// Act
	response, err := (&http.Client{}).Do(request)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	defer response.Body.Close()

	// Assert
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 for the holder's own desktop", response.StatusCode)
	}
}

func mustGrant(t *testing.T, grants *security.GrantManager) string {
	t.Helper()
	token, _, err := grants.New("test", "desk-1", "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return token
}

func TestClaimRecordsTheForwardedClientAddress(t *testing.T) {
	// Arrange: the load balancer in front of this deployment does not reliably
	// preserve the source address, so RemoteAddr alone shows a node rather than
	// a person. The forwarded header is preferred for display.
	hold := make(chan struct{})
	defer close(hold)
	registry := newStubSessionRegistry()
	portal, grants := exclusivePortal(t, fakeRouteResolver{route: upstreamHoldingWebSocket(t, hold)}, registry)
	token := mustGrant(t, grants)

	connection, err := net.Dial("tcp", strings.TrimPrefix(portal.URL, "http://"))
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer connection.Close()

	// Act
	_, _ = fmt.Fprintf(
		connection,
		"GET /desktop/test/desk-1/websockify HTTP/1.1\r\nHost: portal\r\n"+
			"Upgrade: websocket\r\nConnection: Upgrade\r\n"+
			"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n"+
			"X-Forwarded-For: 203.0.113.7, 10.0.0.1\r\n"+
			"Cookie: %s=%s; %s=browser-a\r\n\r\n",
		grantCookieName, token, desktopHolderCookieName,
	)
	_ = connection.SetReadDeadline(time.Now().Add(5 * time.Second))
	buffer := make([]byte, 256)
	if _, err := connection.Read(buffer); err != nil {
		t.Fatalf("read response: %v", err)
	}

	// Assert: the originating client, not the intermediary
	if got := registry.clientIP(); got != "203.0.113.7" {
		t.Fatalf("recorded client = %q, want 203.0.113.7", got)
	}
}
