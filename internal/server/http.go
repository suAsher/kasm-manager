package server

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"time"
)

// DesktopKeepAlivePeriod probes every 30 seconds. Linux gives up after roughly
// nine failed probes, so a client that disappears without closing is detected
// in about five minutes rather than the default two hours.
const DesktopKeepAlivePeriod = 30 * time.Second

// DesktopSessionTTL bounds how long a desktop stays reserved for a client that
// stopped renewing.
//
// It is the recovery time after a browser vanishes without closing: short
// enough that somebody locked out by their own dead connection waits rather
// than files a ticket, and comfortably longer than the renewal interval so a
// single missed heartbeat never evicts an active user.
const DesktopSessionTTL = 90 * time.Second

type HTTPServer interface {
	ListenAndServe() error
	Shutdown(context.Context) error
}

// TLSServer is served over HTTPS from a certificate on disk.
type TLSServer interface {
	HTTPServer
	ListenAndServeTLS(certFile, keyFile string) error
}

// APIRunnable adapts the management API to controller-runtime's Runnable and
// opts out of leader election.
//
// controller-runtime gates plain Runnables on leader election by default, which
// is right for the reconcile loop but wrong for the HTTP server: the console and
// the desktop proxy have to serve from every replica. Left gated, a scaled-out
// Deployment reports every pod Ready while only the leader actually listens, so
// the load balancer sends most traffic to backends with a closed port.
type APIRunnable struct {
	Run func(context.Context) error
}

func (runnable APIRunnable) Start(ctx context.Context) error {
	return runnable.Run(ctx)
}

func (runnable APIRunnable) NeedLeaderElection() bool {
	return false
}

// TuneKeepAlive shortens TCP keepalive on inbound connections.
//
// It exists to bound how long a vanished client keeps holding a desktop. A
// browser that is closed sends a FIN and the session is released immediately,
// but a laptop that sleeps or a network that drops sends nothing, and the OS
// default leaves that half-dead socket alive for a couple of hours. With
// exclusive sessions that stale connection locks the real user out, so it has
// to be detected in minutes.
//
// The alternative — an inactivity timeout inside the VNC server — would also
// disconnect people who are merely reading rather than typing, which is a worse
// trade. Keepalive probes distinguish "gone" from "quiet".
func TuneKeepAlive(server *http.Server, period time.Duration) {
	if period <= 0 {
		return
	}
	previous := server.ConnState
	server.ConnState = func(conn net.Conn, state http.ConnState) {
		if state == http.StateNew {
			if tcp := underlyingTCPConn(conn); tcp != nil {
				_ = tcp.SetKeepAlive(true)
				_ = tcp.SetKeepAlivePeriod(period)
			}
		}
		if previous != nil {
			previous(conn, state)
		}
	}
}

// underlyingTCPConn unwraps the TLS layer to reach the socket the keepalive
// settings apply to.
func underlyingTCPConn(conn net.Conn) *net.TCPConn {
	for range 4 {
		switch typed := conn.(type) {
		case *net.TCPConn:
			return typed
		case *tls.Conn:
			conn = typed.NetConn()
		default:
			return nil
		}
	}
	return nil
}

// DisableHTTP2 turns off HTTP/2 on a TLS listener.
//
// Desktop sessions are tunnelled over WebSocket, whose handshake relies on the
// HTTP/1.1 "Connection: Upgrade" mechanism. HTTP/2 forbids that header, so when
// a browser negotiates h2 the upgrade never reaches the workspace and the
// session fails to connect. Go enables h2 automatically for TLS servers, so it
// has to be switched off explicitly. Nothing is lost: each session is a single
// long-lived connection, which is exactly the case h2 multiplexing does not
// help.
func DisableHTTP2(server *http.Server) {
	server.TLSNextProto = map[string]func(*http.Server, *tls.Conn, http.Handler){}
}

// RunHTTPS serves over TLS when a certificate pair is configured and falls back
// to plain HTTP otherwise. The portal needs TLS: browsers refuse Secure cookies
// and restrict several capabilities on insecure origins.
func RunHTTPS(ctx context.Context, server TLSServer, certFile, keyFile string) error {
	return RunHTTPSWithDrain(ctx, server, certFile, keyFile, nil, 0)
}

// RunHTTPSWithDrain serves over TLS and, on shutdown, keeps serving desktop
// streams that are still running until they end or the timeout expires.
func RunHTTPSWithDrain(
	ctx context.Context,
	server TLSServer,
	certFile string,
	keyFile string,
	drain *DrainTracker,
	drainTimeout time.Duration,
) error {
	if certFile == "" || keyFile == "" {
		return runServer(ctx, server, server.ListenAndServe, drain, drainTimeout)
	}
	return runServer(ctx, server, func() error {
		return server.ListenAndServeTLS(certFile, keyFile)
	}, drain, drainTimeout)
}

func RunHTTP(ctx context.Context, httpServer HTTPServer) error {
	return runServer(ctx, httpServer, httpServer.ListenAndServe, nil, 0)
}

// runServer shuts down in two stages.
//
// Shutdown alone is not enough: Go stops tracking a connection once it has been
// hijacked for a WebSocket upgrade, so it returns while desktop streams are
// still running and the process then exits from under them. The second stage
// waits on the tracker that does know about them.
func runServer(
	ctx context.Context,
	httpServer HTTPServer,
	listen func() error,
	drain *DrainTracker,
	drainTimeout time.Duration,
) error {
	result := make(chan error, 1)
	go func() {
		result <- listen()
	}()

	select {
	case err := <-result:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		// Stop accepting, and let idle keep-alive connections go. Streams that
		// have been upgraded are untouched by this.
		shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownContext); err != nil {
			return err
		}
		waitForDrain(drain, drainTimeout)
		err := <-result
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func waitForDrain(drain *DrainTracker, timeout time.Duration) {
	if drain == nil || drain.Active() == 0 {
		return
	}
	if timeout <= 0 {
		timeout = DefaultDrainTimeout
	}
	drainContext, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	drain.Wait(drainContext)
}
