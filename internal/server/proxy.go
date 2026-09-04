package server

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/platform"
	"wellspiking.ai/platform/kasm-manager/internal/security"
)

// WorkspaceRouteResolver resolves a workspace to its in-cluster endpoint and
// credentials. Implemented by platform.WorkspaceManager.
type WorkspaceRouteResolver interface {
	ResolveRoute(context.Context, string, string) (platform.WorkspaceRoute, error)
}

// DesktopSessionLister reports live desktop occupancy for the console listing.
type DesktopSessionLister interface {
	List(ctx context.Context) (map[string]platform.DesktopSession, error)
}

// DesktopSessionReleaser frees a desktop's seat regardless of who holds it.
// Split from the registry interface so the operator console is handed exactly
// this one power and not the ability to claim a desktop for itself.
type DesktopSessionReleaser interface {
	ReleaseAny(ctx context.Context, namespace, name string) error
}

// DesktopSessionRecorder remembers when a desktop was last used.
//
// Separate from the registry because the lease is gone the instant a viewer
// disconnects, which is precisely when this needs writing: without a durable
// mark, nothing can answer which of a hundred idle desktops is safe to stop.
type DesktopSessionRecorder interface {
	RecordSessionEnd(ctx context.Context, namespace, name string, endedAt time.Time) error
}

// DesktopSessionRegistry arbitrates who may hold a desktop.
// Implemented by platform.SessionRegistry.
type DesktopSessionRegistry interface {
	Claim(ctx context.Context, namespace, name, holder, clientIP string) (platform.DesktopSession, bool, error)
	Peek(ctx context.Context, namespace, name string) (platform.DesktopSession, bool, error)
	Renew(ctx context.Context, namespace, name, holder string, sawTraffic bool) (bool, error)
	Release(ctx context.Context, namespace, name, holder string) error
	TTL() time.Duration
}

// stalledRenewalsBeforeRestart is how many heartbeats may pass with the viewer
// sending and the desktop drawing nothing before the desktop is restarted.
//
// KasmVNC deadlocks inside its own socket plumbing every so often: the X main
// loop parks, the screen stops changing, and everything else keeps looking
// healthy — processes alive, port answering, liveness probe passing, pod Ready.
// The only signal that separates it from a person reading quietly is that the
// person is still typing while nothing comes back.
//
// At a third of the lease TTL per heartbeat this is about two minutes. Long
// enough that a brief stall is not mistaken for a deadlock; short enough that
// somebody staring at a frozen screen is not left there.
const stalledRenewalsBeforeRestart = 4

// desktopClaimTimeout bounds every registry round trip made while setting up a
// desktop stream. It exists because an unbounded call once wedged every desktop
// in the cluster: a cached client whose informer could not sync blocked on read
// forever, and the connection blocked with it.
const desktopClaimTimeout = 5 * time.Second

type proxyHandler struct {
	auth     authHandler
	routes   *routeCache
	sessions DesktopSessionRegistry
	recorder DesktopSessionRecorder
	drain    *DrainTracker
	proxy    *httputil.ReverseProxy
}

func newProxyHandler(
	auth authHandler,
	resolver WorkspaceRouteResolver,
	sessions DesktopSessionRegistry,
	recorder DesktopSessionRecorder,
	drain *DrainTracker,
	ttl time.Duration,
) *proxyHandler {
	handler := &proxyHandler{
		auth:     auth,
		routes:   newRouteCache(resolver, ttl),
		sessions: sessions,
		recorder: recorder,
		drain:    drain,
	}
	handler.proxy = &httputil.ReverseProxy{
		Rewrite:       rewriteWorkspaceRequest,
		Transport:     workspaceTransport(),
		FlushInterval: -1,
		ErrorHandler: func(writer http.ResponseWriter, request *http.Request, _ error) {
			setNoStore(writer)
			if isBrowserNavigation(request) {
				writeDesktopUnreachablePage(writer)
				return
			}
			writeError(
				writer,
				http.StatusBadGateway,
				"WORKSPACE_UNREACHABLE",
				"The workspace session could not be reached",
			)
		},
	}
	return handler
}

// desktopResponseHeaderTimeout bounds how long the proxy waits for a workspace
// to begin answering.
//
// Without it, a desktop whose VNC server has deadlocked holds the viewer
// forever: the kernel completes the TCP handshake without the process, so the
// connection looks established while no response is ever written, and the
// browser sits on "connecting" with the seat still taken. Generous enough that a
// loaded desktop is not mistaken for a dead one — the failure it catches lasts
// hours, not seconds. Shortened by tests.
var desktopResponseHeaderTimeout = 30 * time.Second

// workspaceTransport talks to KasmVNC over HTTPS. Every workspace serves a
// self-signed certificate generated inside its own container, so there is no
// chain to verify; the connection never leaves the cluster network and the
// NetworkPolicy restricts it to workspace pods.
func workspaceTransport() *http.Transport {
	return &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSClientConfig:       &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // per-pod self-signed certificate
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: desktopResponseHeaderTimeout,
		MaxIdleConns:          512,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     false,
	}
}

type routedRequestKey struct{}

type routedRequest struct {
	route  platform.WorkspaceRoute
	prefix string
}

// serve authorises the caller, resolves the workspace and hands the connection
// to the reverse proxy.
func (handler *proxyHandler) serve(writer http.ResponseWriter, request *http.Request) {
	namespace := chi.URLParam(request, "namespace")
	name := chi.URLParam(request, "name")
	prefix := desktopPrefix(namespace, name)

	if !handler.authorize(writer, request, namespace, name) {
		handler.rejectUnauthorized(writer, request)
		return
	}

	// Canonicalise the session entry point. KasmVNC resolves its assets
	// relative to the current directory, so the page must be served from a
	// trailing slash, and it needs the "path" query to aim its WebSocket at
	// this prefix. Redirecting on both counts means a bookmarked or
	// hand-copied desktop URL still connects instead of loading a dead page.
	sessionPath := kasmv1alpha1.PortalDesktopPath(namespace, name)
	if request.URL.Path == prefix ||
		(request.URL.Path == sessionPath && !request.URL.Query().Has("path")) {
		http.Redirect(
			writer,
			request,
			kasmv1alpha1.PortalDesktopPathWithQuery(namespace, name),
			http.StatusFound,
		)
		return
	}

	// The holder identity has to exist before the desktop page opens its
	// WebSocket, because the upgrade request is where the seat is claimed and a
	// cookie cannot be set on a connection that is already switching protocols.
	holder := handler.ensureHolder(writer, request, namespace, name)

	route, err := handler.routes.resolve(request.Context(), namespace, name)
	if err != nil {
		handler.wakeWorkspace(request, namespace, name, err)
		writeRouteError(writer, request, err)
		return
	}

	// Desktop streams are long-lived; the server-wide write deadline would cut
	// them off mid-session.
	if controller := http.NewResponseController(writer); controller != nil {
		_ = controller.SetWriteDeadline(time.Time{})
		_ = controller.SetReadDeadline(time.Time{})
	}

	// Turn a second visitor away here, on the page, rather than at the
	// handshake. The refusal is identical either way, but a browser does not
	// hand the WebSocket's status code to the page, so a rejection there
	// surfaces as the client's generic "cannot reach the server" — which reads
	// as a fault rather than as somebody else being on the desktop.
	if isBrowserNavigation(request) &&
		handler.occupiedByOther(writer, request, namespace, name, holder) {
		return
	}

	if isWebSocketUpgrade(request) {
		// Counting bytes on the stream is what lets an operator tell a desktop
		// somebody is reading from one whose browser died without the network
		// noticing. Both hold a seat; only one of them should be taken back.
		activity := newStreamActivity()
		release, ok := handler.holdDesktop(writer, request, namespace, name, holder, activity)
		if !ok {
			return
		}
		defer release()
		// Registering here rather than for every request means shutdown waits
		// for desktop streams and nothing else: an asset fetch that happens to
		// be in flight should not hold a deploy open.
		defer handler.drain.Begin()()
		writer = activity.wrap(writer)
	}

	routed := context.WithValue(request.Context(), routedRequestKey{}, routedRequest{
		route:  route,
		prefix: prefix,
	})
	handler.proxy.ServeHTTP(writer, request.WithContext(routed))
}

// wakeWorkspace starts a desktop that was stopped to reclaim its memory.
//
// Idle desktops are stopped because a hundred of them fill three nodes whether
// or not anybody is connected. That only works if coming back is free: the
// person opens the same link as always and the desktop starts underneath them.
// Without this the link leads to a page that says "starting" and then waits
// forever on a desktop nothing is starting.
//
// The signed link is the authority. It names one namespace and one workspace, so
// there is nothing here to aim at anything else, and a caller without a valid
// grant was already turned away before this point.
func (handler *proxyHandler) wakeWorkspace(
	request *http.Request,
	namespace string,
	name string,
	resolveErr error,
) {
	// Only a stopped workspace. Every other failure — missing, forbidden,
	// unreachable — is something starting a desktop cannot fix.
	if !errors.Is(resolveErr, platform.ErrInvalid) {
		return
	}
	workspaces := handler.auth.config.Workspaces
	if workspaces == nil {
		return
	}
	// Detached from the request: the person will very likely have given up on
	// this particular retry before the workspace is running, and the start must
	// happen anyway. The retrying page is what carries them across.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(request.Context()), desktopClaimTimeout)
	defer cancel()
	if _, err := workspaces.Action(ctx, namespace, name, platform.ActionRequest{
		Action: "start",
	}); err != nil {
		slog.Warn(
			"could not start a stopped desktop for a valid link",
			"workspace", namespace+"/"+name,
			"error", err,
		)
		return
	}
	slog.Info("starting a stopped desktop for a valid link", "workspace", namespace+"/"+name)
}

// occupiedByOther renders the busy page when somebody else holds the desktop,
// and reports whether it did. It only ever reads: taking the seat on a page load
// would evict the person actually connected.
func (handler *proxyHandler) occupiedByOther(
	writer http.ResponseWriter,
	request *http.Request,
	namespace string,
	name string,
	holder string,
) bool {
	if handler.sessions == nil || holder == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(request.Context(), desktopClaimTimeout)
	defer cancel()
	session, live, err := handler.sessions.Peek(ctx, namespace, name)
	if err != nil || !live || session.Holder == holder {
		return false
	}
	writeDesktopBusyPage(writer, handler.freesIn(session))
	return true
}

// holdDesktop claims the desktop for the duration of one stream.
//
// Exclusivity is enforced here rather than in the VNC server because Xvnc's own
// NeverShared has no notion of time: a client slot it fails to release — which
// it demonstrably does, even on a clean disconnect — locks the desktop out
// permanently and can only be cleared by restarting the pod. A lease expires on
// its own, so the worst case is a wait rather than an outage.
//
// It fails open. If the API server cannot be reached, letting people onto their
// desktops matters more than guaranteeing that only one of them gets there.
func (handler *proxyHandler) holdDesktop(
	writer http.ResponseWriter,
	request *http.Request,
	namespace string,
	name string,
	holder string,
	activity *streamActivity,
) (func(), bool) {
	if handler.sessions == nil || holder == "" {
		return func() {}, true
	}
	// Bounded, because a desktop connection must never be hostage to the API
	// server. Combined with failing open, the worst a registry problem can cost
	// is a few seconds before the stream is allowed through anyway.
	claimCtx, cancel := context.WithTimeout(request.Context(), desktopClaimTimeout)
	defer cancel()
	clientIP := desktopClientAddress(request)
	session, acquired, err := handler.sessions.Claim(claimCtx, namespace, name, holder, clientIP)
	if err != nil {
		return func() {}, true
	}
	if !acquired {
		logSessionEvent(SessionEvent{
			Namespace: namespace,
			Workspace: name,
			Holder:    holder,
			ClientIP:  clientIP,
			Outcome:   sessionOutcomeRefused,
		})
		writeDesktopBusyPage(writer, handler.freesIn(session))
		return nil, false
	}

	startedAt := time.Now()
	logSessionEvent(SessionEvent{
		Namespace: namespace,
		Workspace: name,
		Holder:    holder,
		ClientIP:  clientIP,
		Outcome:   sessionOutcomeStarted,
	})

	stop := handler.heartbeat(namespace, name, holder, activity)
	return func() {
		stop()
		logSessionEvent(SessionEvent{
			Namespace: namespace,
			Workspace: name,
			Holder:    holder,
			ClientIP:  clientIP,
			Outcome:   sessionOutcomeEnded,
			Duration:  time.Since(startedAt),
		})
		// The request context is already cancelled once the stream ends, so the
		// release needs a context of its own or it would never reach the API
		// server and the seat would stay taken until the lease expired.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(request.Context()), 5*time.Second)
		defer cancel()
		_ = handler.sessions.Release(ctx, namespace, name, holder)
		handler.recordSessionEnd(ctx, namespace, name)
	}, true
}

// restartStalledDesktop power-cycles a desktop that has stopped drawing.
//
// Restarting is a blunt remedy and it costs the person whatever they had open,
// but it is the only one: the deadlock is inside KasmVNC and clears no other
// way. Doing it here rather than waiting for somebody to report a black screen
// turns a half-hour outage into about ten seconds.
func (handler *proxyHandler) restartStalledDesktop(ctx context.Context, namespace, name string) {
	workspaces := handler.auth.config.Workspaces
	if workspaces == nil {
		return
	}
	slog.Warn(
		"restarting a desktop that stopped drawing while its viewer was still sending",
		"workspace", namespace+"/"+name,
		"afterHeartbeats", stalledRenewalsBeforeRestart,
	)
	restartCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), desktopClaimTimeout)
	defer cancel()
	if _, err := workspaces.Action(restartCtx, namespace, name, platform.ActionRequest{
		Action: "restart",
	}); err != nil {
		slog.Warn("could not restart a stalled desktop", "workspace", namespace+"/"+name, "error", err)
	}
}

// recordSessionEnd marks when this desktop was last used. Best effort: a viewer
// leaving must not be delayed, and a lost write only means the console reports
// an older idle mark than it should.
func (handler *proxyHandler) recordSessionEnd(ctx context.Context, namespace, name string) {
	if handler.recorder == nil {
		return
	}
	_ = handler.recorder.RecordSessionEnd(ctx, namespace, name, time.Now().UTC())
}

// heartbeat keeps the lease alive while the stream is open. It renews at a
// third of the lifetime so a single failed renewal — a blip, a leader change —
// does not drop a desktop out from under someone who is still working.
func (handler *proxyHandler) heartbeat(
	namespace, name, holder string,
	activity *streamActivity,
) func() {
	interval := handler.sessions.TTL() / 3
	if interval < time.Second {
		interval = time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		stalled := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				fromClient, toClient := activity.movedSinceLastCheck()
				switch {
				case toClient:
					stalled = 0
				case fromClient:
					// Input arriving with nothing drawn in reply. One round of
					// this is unremarkable; several in a row is the deadlock.
					stalled++
				}
				if stalled == stalledRenewalsBeforeRestart {
					handler.restartStalledDesktop(ctx, namespace, name)
				}
				renewCtx, cancelRenew := context.WithTimeout(ctx, desktopClaimTimeout)
				renewed, err := handler.sessions.Renew(
					renewCtx,
					namespace,
					name,
					holder,
					fromClient || toClient,
				)
				cancelRenew()
				if err == nil && !renewed {
					// Somebody else holds the desktop now; this stream is stale.
					// Worth a line of its own: a displaced stream is the shape of
					// a problem, not of somebody leaving.
					logSessionEvent(SessionEvent{
						Namespace: namespace,
						Workspace: name,
						Holder:    holder,
						Outcome:   sessionOutcomeDisplaced,
					})
					return
				}
			}
		}
	}()
	return cancel
}

func (handler *proxyHandler) freesIn(session platform.DesktopSession) time.Duration {
	ttl := handler.sessions.TTL()
	if session.RenewedAt.IsZero() {
		return ttl
	}
	remaining := time.Until(session.RenewedAt.Add(ttl))
	if remaining < 0 {
		return 0
	}
	return remaining
}

// desktopClientAddress reports where a viewer connected from, for display to an
// operator trying to work out who is on a desktop.
//
// It prefers the forwarded address because the load balancer in front of this
// deployment does not always preserve the source address, which leaves
// RemoteAddr showing a node rather than a person. That header is client-settable
// in principle, so this value is only ever shown — never used to decide access.
func desktopClientAddress(request *http.Request) string {
	forwarded := request.Header.Get("X-Forwarded-For")
	if forwarded != "" {
		first, _, _ := strings.Cut(forwarded, ",")
		if candidate := strings.TrimSpace(first); candidate != "" {
			return candidate
		}
	}
	return clientIP(request)
}

// isWebSocketUpgrade reports whether this request opens the desktop stream. Only
// the stream takes a seat: the page and its assets must stay loadable so that a
// turned-away visitor can still be shown why.
func isWebSocketUpgrade(request *http.Request) bool {
	if !strings.EqualFold(request.Header.Get("Upgrade"), "websocket") {
		return false
	}
	for _, token := range strings.Split(request.Header.Get("Connection"), ",") {
		if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
			return true
		}
	}
	return false
}

// ensureHolder reads, or issues, the opaque per-browser identifier used to tell
// "the same person refreshing" apart from "a second person".
//
// It is scoped to this desktop's path so that one browser can hold several
// desktops at once, and it carries no expiry: closing the browser drops it,
// which is exactly when the seat should stop being reserved for that person.
func (handler *proxyHandler) ensureHolder(
	writer http.ResponseWriter,
	request *http.Request,
	namespace string,
	name string,
) string {
	cookieName := handler.auth.config.desktopHolderCookieName()
	if cookie, err := request.Cookie(cookieName); err == nil && cookie.Value != "" {
		return cookie.Value
	}
	holder, err := security.GenerateToken()
	if err != nil {
		return ""
	}
	http.SetCookie(writer, &http.Cookie{
		Name:     cookieName,
		Value:    holder,
		Path:     kasmv1alpha1.PortalDesktopPath(namespace, name),
		Secure:   handler.auth.config.cookieSecure(),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	return holder
}

// rejectUnauthorized answers an unauthorised request on a desktop URL.
//
// A browser navigating here gets a readable page rather than a raw JSON body or
// a bounce to the console. Whoever is holding a desktop link is an end user,
// not an operator: sending them to the administrator login would put a page in
// front of them that they should never see, and it would not help them anyway.
//
// Which page depends on what they arrived with. Somebody whose grant cookie has
// aged out is told their access expired; somebody who never had one — almost
// always because a /desktop/ address was forwarded to them — is told they need
// a link, because "expired" would send them chasing the wrong problem.
func (handler *proxyHandler) rejectUnauthorized(writer http.ResponseWriter, request *http.Request) {
	setNoStore(writer)
	if isBrowserNavigation(request) {
		if handler.hadGrant(request) {
			writeSessionExpiredPage(writer)
			return
		}
		writeDesktopLinkRequiredPage(writer)
		return
	}
	writeError(writer, http.StatusForbidden, "FORBIDDEN", "No access to this workspace")
}

// hadGrant reports whether the request carried a grant cookie at all,
// regardless of whether it still verifies. It distinguishes "your link ran out"
// from "you were never given one".
func (handler *proxyHandler) hadGrant(request *http.Request) bool {
	cookie, err := request.Cookie(handler.auth.config.grantCookieName())
	return err == nil && cookie.Value != ""
}

// isBrowserNavigation reports whether this is a top-level page load rather than
// a sub-resource or an API call, so only real navigations get redirected.
func isBrowserNavigation(request *http.Request) bool {
	if request.Method != http.MethodGet {
		return false
	}
	if request.Header.Get("Sec-Fetch-Mode") == "navigate" {
		return true
	}
	if request.Header.Get("Sec-Fetch-Dest") != "" {
		return false
	}
	return strings.Contains(request.Header.Get("Accept"), "text/html")
}

// authorize accepts either an administrator session or a workspace-scoped
// grant. A grant issued for one workspace never authorises another.
func (handler *proxyHandler) authorize(
	writer http.ResponseWriter,
	request *http.Request,
	namespace string,
	name string,
) bool {
	if _, claims, err := handler.auth.authenticate(request); err == nil {
		// Sliding the session on desktop traffic keeps an administrator from
		// being logged out mid-session by the idle timeout: the console API is
		// not being called while someone is simply using a desktop.
		if token, refreshed, err := handler.auth.config.Sessions.Refresh(claims); err == nil {
			setSessionCookie(
				writer,
				handler.auth.config.sessionCookieName(),
				token,
				refreshed.AbsoluteExpiresAt,
				handler.auth.config.Sessions.AbsoluteTimeout(),
				handler.auth.config.cookieSecure(),
			)
		}
		return true
	}
	if handler.auth.config.Grants == nil {
		return false
	}
	cookie, err := request.Cookie(handler.auth.config.grantCookieName())
	if err != nil || cookie.Value == "" {
		return false
	}
	claims, err := handler.auth.config.Grants.Verify(cookie.Value)
	if err != nil {
		return false
	}
	if !claims.Authorizes(namespace, name) {
		return false
	}
	handler.slideGrant(writer, request, claims)
	return true
}

// slideGrant extends a grant that is being used.
//
// Without this an access link is a hard deadline: every user would need a fresh
// link on a fixed schedule no matter how actively they work. Re-issuing while
// the desktop is in use means a link is handed out once and only genuinely
// dormant users ever need a new one. The refresh is skipped until the grant is
// past its half-life so that loading a page full of assets does not re-sign a
// cookie on every request.
func (handler *proxyHandler) slideGrant(
	writer http.ResponseWriter,
	request *http.Request,
	claims security.GrantClaims,
) {
	ttl := handler.grantTTL(request)
	if !handler.auth.config.Grants.NeedsRenewal(claims, ttl) {
		return
	}

	token, refreshed, err := handler.auth.config.Grants.New(
		claims.Namespace,
		claims.Name,
		claims.Subject,
		ttl,
	)
	if err != nil {
		return
	}
	http.SetCookie(writer, &http.Cookie{
		Name:     handler.auth.config.grantCookieName(),
		Value:    token,
		Path:     kasmv1alpha1.PortalDesktopPath(claims.Namespace, claims.Name),
		Expires:  refreshed.ExpiresAt,
		MaxAge:   int(refreshed.ExpiresAt.Sub(refreshed.IssuedAt).Seconds()),
		Secure:   handler.auth.config.cookieSecure(),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (handler *proxyHandler) grantTTL(request *http.Request) time.Duration {
	portal := portalSettings(request, handler.auth.config)
	if portal.AccessLinkTTL != nil && portal.AccessLinkTTL.Duration > 0 {
		return portal.AccessLinkTTL.Duration
	}
	return handler.auth.config.Grants.TTL()
}

func rewriteWorkspaceRequest(request *httputil.ProxyRequest) {
	routed, ok := request.In.Context().Value(routedRequestKey{}).(routedRequest)
	if !ok {
		return
	}

	target := &url.URL{
		Scheme: "https",
		Host:   net.JoinHostPort(routed.route.Host, fmt.Sprint(routed.route.Port)),
	}
	request.SetURL(target)
	request.Out.URL.Path = strings.TrimPrefix(request.In.URL.Path, routed.prefix)
	if request.Out.URL.Path == "" {
		request.Out.URL.Path = "/"
	}
	request.Out.URL.RawPath = ""
	request.Out.Host = target.Host

	// End users never see VNC credentials: the proxy authenticates on their
	// behalf and strips anything the client tried to send.
	request.Out.Header.Del("Authorization")
	request.Out.Header.Del("Cookie")
	request.Out.Header.Set("Authorization", basicAuthorization(
		routed.route.Username,
		routed.route.Password,
	))
	request.SetXForwarded()
}

func basicAuthorization(username, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
}

func desktopPrefix(namespace, name string) string {
	return kasmv1alpha1.PortalDesktopPrefix + "/" + namespace + "/" + name
}

// writeRouteError explains a failure to whoever asked.
//
// A browser navigating to a desktop gets a page it can read and act on; anything
// else — an asset fetch, the KasmVNC client's own requests — keeps the JSON
// body it expects. Sending an end user a JSON error was the old behaviour and it
// told them nothing they could use.
func writeRouteError(writer http.ResponseWriter, request *http.Request, err error) {
	setNoStore(writer)
	browser := isBrowserNavigation(request)
	switch {
	case errors.Is(err, platform.ErrNotFound):
		if browser {
			writeDesktopMissingPage(writer)
			return
		}
		writeError(writer, http.StatusNotFound, "NOT_FOUND", "Workspace not found")
	case errors.Is(err, platform.ErrInvalid):
		if browser {
			writeDesktopStartingPage(writer)
			return
		}
		writeError(writer, http.StatusConflict, "WORKSPACE_UNAVAILABLE", "The workspace is not running")
	case errors.Is(err, platform.ErrForbidden):
		if browser {
			writeSessionExpiredPage(writer)
			return
		}
		writeError(writer, http.StatusForbidden, "FORBIDDEN", "No access to this workspace")
	default:
		if browser {
			writeDesktopUnreachablePage(writer)
			return
		}
		writeError(writer, http.StatusBadGateway, "WORKSPACE_UNREACHABLE", "The workspace session could not be reached")
	}
}
