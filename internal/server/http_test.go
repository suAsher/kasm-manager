package server

import (
	"context"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunHTTPShutsDownWhenContextStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fake := &fakeHTTPServer{
		started: make(chan struct{}),
		stopped: make(chan struct{}),
	}
	result := make(chan error, 1)
	go func() {
		result <- RunHTTP(ctx, fake)
	}()
	<-fake.started
	cancel()

	if err := <-result; err != nil {
		t.Fatalf("RunHTTP() error = %v", err)
	}
	if !fake.shutdownCalled {
		t.Fatal("Shutdown() was not called")
	}
}

type fakeHTTPServer struct {
	once           sync.Once
	started        chan struct{}
	stopped        chan struct{}
	shutdownCalled bool
}

func (server *fakeHTTPServer) ListenAndServe() error {
	server.once.Do(func() { close(server.started) })
	<-server.stopped
	return http.ErrServerClosed
}

func (server *fakeHTTPServer) Shutdown(context.Context) error {
	server.shutdownCalled = true
	close(server.stopped)
	return nil
}

// TestAPIRunnableOptsOutOfLeaderElection guards a failure mode that only shows
// up with more than one replica: controller-runtime gates plain Runnables on
// leader election, so a leader-gated API server leaves every non-leader pod
// Ready with a closed serving port.
func TestAPIRunnableOptsOutOfLeaderElection(t *testing.T) {
	// Arrange
	started := make(chan struct{})
	runnable := APIRunnable{
		Run: func(context.Context) error {
			close(started)
			return nil
		},
	}

	// Assert: controller-runtime discovers this through the interface, so the
	// method has to exist with this exact shape.
	var elector interface{ NeedLeaderElection() bool } = runnable
	if elector.NeedLeaderElection() {
		t.Fatal("the management API must run on every replica, not just the leader")
	}

	// Act
	if err := runnable.Start(context.Background()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	select {
	case <-started:
	default:
		t.Fatal("Start() did not invoke Run")
	}
}

// TestTuneKeepAliveConfiguresNewConnections: with exclusive sessions a client
// that vanishes without closing holds the desktop until its socket is reaped,
// so inbound keepalive has to be short enough to notice within minutes.
func TestTuneKeepAliveConfiguresNewConnections(t *testing.T) {
	// Arrange
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}
	defer listener.Close()

	seen := make(chan net.Conn, 1)
	server := &http.Server{
		Handler: http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			writer.WriteHeader(http.StatusOK)
		}),
		ReadHeaderTimeout: time.Second,
	}
	// The hook fires on the server goroutine, so the flag has to be race-free.
	var priorCalled atomic.Bool
	server.ConnState = func(net.Conn, http.ConnState) { priorCalled.Store(true) }
	TuneKeepAlive(server, DesktopKeepAlivePeriod)
	server.ConnState = wrapConnState(server.ConnState, seen)
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Close() }()

	// Act
	response, err := http.Get("http://" + listener.Addr().String() + "/")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	defer response.Body.Close()

	// Assert
	select {
	case conn := <-seen:
		if underlyingTCPConn(conn) == nil {
			t.Fatal("keepalive was not applied to a TCP connection")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no connection observed")
	}
	if !priorCalled.Load() {
		t.Fatal("TuneKeepAlive dropped an existing ConnState hook")
	}
}

func wrapConnState(
	next func(net.Conn, http.ConnState),
	seen chan<- net.Conn,
) func(net.Conn, http.ConnState) {
	return func(conn net.Conn, state http.ConnState) {
		if next != nil {
			next(conn, state)
		}
		if state == http.StateNew {
			select {
			case seen <- conn:
			default:
			}
		}
	}
}
