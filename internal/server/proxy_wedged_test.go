package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"wellspiking.ai/platform/kasm-manager/internal/platform"
)

// wedgedUpstream is a workspace that accepts connections and never answers.
//
// This is what a deadlocked KasmVNC looks like from outside: the TCP handshake
// completes in the kernel without the process taking part, TLS negotiates, and
// then nothing — no status line, ever. It kept a viewer on "connecting"
// indefinitely and left the desktop's seat taken the whole time.
func wedgedUpstream(t *testing.T) *httptest.Server {
	t.Helper()
	blocked := make(chan struct{})
	t.Cleanup(func() { close(blocked) })
	server := httptest.NewTLSServer(http.HandlerFunc(
		func(_ http.ResponseWriter, request *http.Request) {
			select {
			case <-blocked:
			case <-request.Context().Done():
			}
		},
	))
	t.Cleanup(server.Close)
	return server
}

func withShortHeaderTimeout(t *testing.T) {
	t.Helper()
	original := desktopResponseHeaderTimeout
	desktopResponseHeaderTimeout = 300 * time.Millisecond
	t.Cleanup(func() { desktopResponseHeaderTimeout = original })
}

func TestAWedgedDesktopGivesUpInsteadOfHangingTheViewer(t *testing.T) {
	// Arrange
	withShortHeaderTimeout(t)
	upstream := wedgedUpstream(t)
	registry := newStubSessionRegistry()
	portal, grants := exclusivePortal(t, fakeRouteResolver{route: workspaceRouteFor(t, upstream.URL)}, registry)
	token, _, err := grants.New("test", "desk-1", "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	request, _ := http.NewRequest(http.MethodGet, portal.URL+"/desktop/test/desk-1/?path=x", nil)
	request.AddCookie(&http.Cookie{Name: grantCookieName, Value: token})
	request.Header.Set("Accept", "text/html")

	// Act
	response, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
	if err != nil {
		t.Fatalf("Do() error = %v: the viewer was left hanging", err)
	}
	defer response.Body.Close()
	body := make([]byte, 4096)
	read, _ := response.Body.Read(body)

	// Assert
	if response.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", response.StatusCode)
	}
	if !strings.Contains(string(body[:read]), "无法连接") {
		t.Fatalf("body did not explain the problem to the person reading it: %s", body[:read])
	}
}

func TestAWedgedDesktopDoesNotKeepItsSeatTaken(t *testing.T) {
	// Arrange: the seat is claimed on the upgrade, before anyone knows the
	// desktop will not answer. It has to be given back when it turns out that
	// way, or one broken desktop also locks out everybody who tries it next.
	withShortHeaderTimeout(t)
	upstream := wedgedUpstream(t)
	registry := newStubSessionRegistry()
	portal, grants := exclusivePortal(t, fakeRouteResolver{route: workspaceRouteFor(t, upstream.URL)}, registry)
	token, _, err := grants.New("test", "desk-1", "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	// Act
	stream, status := openDesktopStream(t, portal, token, "browser-a")
	defer stream.Close()

	// Assert
	if strings.Contains(status, "101") {
		t.Fatalf("status = %q, want a failure: the desktop never answered", firstLine(status))
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if registry.heldBy("test", "desk-1") == "" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the seat stayed taken by a stream that never carried anything")
}

func TestTheIdleMarkIsWrittenWhenTheLastViewerLeaves(t *testing.T) {
	// Arrange: the session lease is deleted on disconnect, so unless the moment
	// is written down here, nothing can later answer which idle desktops are safe
	// to stop — and a running desktop costs its 2.4 GiB either way.
	hold := make(chan struct{})
	service := &fakeWorkspaceService{}
	registry := newStubSessionRegistry()
	grants := newGrantManager()
	router := testAuthRouter(t, func(config *Config) {
		config.Grants = grants
		config.Routes = fakeRouteResolver{route: upstreamHoldingWebSocket(t, hold)}
		config.DesktopSessions = registry
		config.Workspaces = service
		config.InsecureCookies = true
	})
	portal := httptest.NewServer(router)
	t.Cleanup(portal.Close)
	token, _, err := grants.New("test", "desk-1", "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	stream, status := openDesktopStream(t, portal, token, "browser-a")
	if !strings.Contains(status, "101") {
		t.Fatalf("status = %q, want the stream to open", firstLine(status))
	}

	// Act: the viewer goes away
	close(hold)
	_ = stream.Close()

	// Assert
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, recorded := range service.recordedSessionEnds() {
			if recorded == "test/desk-1" {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the desktop was never stamped with when it was last used")
}

// stoppedRouteResolver is a workspace that has been stopped to reclaim memory.
type stoppedRouteResolver struct {
	started bool
}

func (resolver *stoppedRouteResolver) ResolveRoute(
	_ context.Context,
	_ string,
	_ string,
) (platform.WorkspaceRoute, error) {
	if resolver.started {
		return platform.WorkspaceRoute{}, fmt.Errorf("%w: still starting", platform.ErrInvalid)
	}
	return platform.WorkspaceRoute{}, fmt.Errorf("%w: workspace is stopped", platform.ErrInvalid)
}

func TestAValidLinkStartsADesktopThatWasStoppedToSaveMemory(t *testing.T) {
	// Arrange: idle desktops are stopped because a hundred of them fill three
	// nodes. That is only tolerable if coming back costs the person nothing but
	// the wait — they open the same link and it starts underneath them.
	service := &fakeWorkspaceService{}
	grants := newGrantManager()
	router := testAuthRouter(t, func(config *Config) {
		config.Grants = grants
		config.Routes = &stoppedRouteResolver{}
		config.Workspaces = service
		config.InsecureCookies = true
	})
	portal := httptest.NewServer(router)
	t.Cleanup(portal.Close)
	token, _, err := grants.New("test", "desk-1", "tester", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	request, _ := http.NewRequest(http.MethodGet, portal.URL+"/desktop/test/desk-1/?path=x", nil)
	request.AddCookie(&http.Cookie{Name: grantCookieName, Value: token})
	request.Header.Set("Accept", "text/html")

	// Act
	response, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	defer response.Body.Close()
	body := make([]byte, 4096)
	read, _ := response.Body.Read(body)

	// Assert
	if service.action.Action != "start" {
		t.Fatalf("action = %q, want the desktop to have been started", service.action.Action)
	}
	if service.actionNamespace != "test" || service.actionName != "desk-1" {
		t.Fatalf(
			"started %s/%s, want the workspace the link names",
			service.actionNamespace,
			service.actionName,
		)
	}
	// The page the person is left on has to be the one that retries, or they sit
	// looking at an error while the desktop comes up behind it.
	if !strings.Contains(string(body[:read]), "正在启动") {
		t.Fatalf("body = %s, want the retrying page", body[:read])
	}
}

func TestAnExpiredLinkCannotStartADesktop(t *testing.T) {
	// Arrange: starting a desktop costs 2.4 GiB of a cluster that is already
	// full, so it must stay behind the same door as viewing one.
	service := &fakeWorkspaceService{}
	router := testAuthRouter(t, func(config *Config) {
		config.Grants = newGrantManager()
		config.Routes = &stoppedRouteResolver{}
		config.Workspaces = service
		config.InsecureCookies = true
	})
	portal := httptest.NewServer(router)
	t.Cleanup(portal.Close)

	request, _ := http.NewRequest(http.MethodGet, portal.URL+"/desktop/test/desk-1/?path=x", nil)
	request.Header.Set("Accept", "text/html")

	// Act
	response, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	defer response.Body.Close()

	// Assert
	if service.action.Action != "" {
		t.Fatalf("action = %q, want nothing started without a valid link", service.action.Action)
	}
}

func TestADesktopThatStopsDrawingIsRestarted(t *testing.T) {
	// Arrange: KasmVNC deadlocks inside its own socket plumbing every so often.
	// The X loop parks, the screen freezes, and every other signal still says
	// healthy — processes alive, port answering, liveness passing, pod Ready.
	// The person keeps typing into a picture that never changes.
	service := &fakeWorkspaceService{}
	registry := newStubSessionRegistry()
	// Three seconds of lease means a heartbeat every second, so the four
	// heartbeats this takes fit in a test rather than in two minutes.
	registry.ttl = 3 * time.Second
	handler := &proxyHandler{
		auth:     authHandler{config: Config{Workspaces: service}},
		sessions: registry,
	}
	registry.holders["test/desk-1"] = "browser-a"
	activity := newStreamActivity()

	stop := handler.heartbeat("test", "desk-1", "browser-a", activity)
	defer stop()

	// Act: the viewer sends and sends; nothing is ever drawn back.
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		activity.fromClient.Add(64)
		if service.actionName == "desk-1" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Assert
	if service.action.Action != "restart" {
		t.Fatalf("action = %q, want the frozen desktop restarted", service.action.Action)
	}
}

func TestAQuietDesktopIsLeftAlone(t *testing.T) {
	// Arrange: somebody reading a static page sends nothing and is sent nothing.
	// Restarting them would throw away their work to fix a problem they do not
	// have.
	service := &fakeWorkspaceService{}
	registry := newStubSessionRegistry()
	registry.ttl = 3 * time.Second
	handler := &proxyHandler{
		auth:     authHandler{config: Config{Workspaces: service}},
		sessions: registry,
	}
	registry.holders["test/desk-1"] = "browser-a"

	// Act
	stop := handler.heartbeat("test", "desk-1", "browser-a", newStreamActivity())
	defer stop()
	time.Sleep(3 * time.Second)

	// Assert
	if service.action.Action != "" {
		t.Fatalf("action = %q, want an idle desktop left alone", service.action.Action)
	}
}
