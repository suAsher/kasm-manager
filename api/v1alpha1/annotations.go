package v1alpha1

import "strings"

const RestartedAtAnnotation = "kasm.wellspiking.ai/restartedAt"

// AccessLinkExpiresAtAnnotation records when the most recently issued access
// link for this workspace stops working.
//
// Grants are stateless signed tokens, so nothing about an issued link is
// otherwise recoverable: without this the console could only say that a link
// might exist, never whether it is still good. It records an expiry rather than
// the token itself, which would be a credential at rest.
const AccessLinkExpiresAtAnnotation = "kasm.wellspiking.ai/accessLinkExpiresAt"

// LastSessionAtAnnotation records when somebody last had this desktop open.
//
// The session lease is deleted the moment a viewer disconnects, so nothing else
// survives to answer "when was this last used" — and that is the question that
// decides which of a hundred idle desktops can be stopped to get their memory
// back. Written when a session ends rather than when it starts, so the value
// reads as "idle since".
const LastSessionAtAnnotation = "kasm.wellspiking.ai/lastSessionAt"

// ClusterConfigName is the name of the singleton cluster-scoped
// KasmClusterConfig.
const ClusterConfigName = "cluster"

// Portal routing constants. The controller derives workspace URLs from them and
// the manager's HTTP server registers the matching routes, so they must stay in
// sync.
const (
	// PortalDesktopPrefix fronts the reverse proxy to a workspace session.
	PortalDesktopPrefix = "/desktop"

	// PortalAccessPrefix redeems a signed access link and hands out a cookie
	// scoped to a single workspace.
	PortalAccessPrefix = "/d"
)

// PortalDesktopPath is the proxy path a workspace session is served from. It
// always ends in a slash: the KasmVNC page resolves its assets relative to the
// current directory.
func PortalDesktopPath(namespace string, name string) string {
	return PortalDesktopPrefix + "/" + namespace + "/" + name + "/"
}

// PortalDesktopPathWithQuery adds the query the KasmVNC client needs to reach
// its WebSocket endpoint through the proxy.
//
// The client builds that URL from its own host/port/path settings rather than
// from the page's location, so by default it always dials the origin root at
// /websockify — which is not a proxy route, and the session never connects even
// though every static asset loaded fine. Overriding the "path" setting through
// the query string points it at the prefixed endpoint instead.
// The client's "shared" flag is deliberately left alone. Measured against
// KasmVNC 4.0, shared=0 does not evict a stale viewer: the server answers the
// new client with "Server is already in use" and refuses it, so one half-dead
// connection would lock the real user out entirely. Sharing is the safer
// failure mode — extra viewers cause redraw artefacts, not a lockout.
func PortalDesktopPathWithQuery(namespace string, name string) string {
	path := PortalDesktopPath(namespace, name)
	return path + "?path=" + strings.TrimPrefix(path, "/") + "websockify"
}
