package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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
