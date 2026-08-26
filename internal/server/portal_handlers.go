package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

const (
	grantCookieName       = "kasm_grant"
	secureGrantCookieName = "__Secure-kasm_grant"

	desktopHolderCookieName       = "kasm_desktop"
	secureDesktopHolderCookieName = "__Secure-kasm_desktop"
	accessLinkTokenQuery          = "t"
	maxAccessLinkBatchItems       = 500
)

type portalHandler struct {
	auth authHandler
}

// AccessLinkRecorder notes when an issued link expires so the console can show
// whether an outstanding link is still good. Implemented by
// platform.WorkspaceManager.
type AccessLinkRecorder interface {
	RecordAccessLink(ctx context.Context, namespace, name string, expiresAt time.Time) error
}

type accessLinkRequest struct {
	Subject string `json:"subject,omitempty"`
}

type accessLink struct {
	Namespace string    `json:"namespace"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type accessLinkTarget struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type batchAccessLinkRequest struct {
	Subject    string             `json:"subject,omitempty"`
	Workspaces []accessLinkTarget `json:"workspaces"`
}

// redeem exchanges a signed access link for a workspace-scoped cookie and sends
// the user into the session. The token travels in the query string only on this
// first hop; afterwards the cookie carries the grant.
func (handler portalHandler) redeem(writer http.ResponseWriter, request *http.Request) {
	namespace := chi.URLParam(request, "namespace")
	name := chi.URLParam(request, "name")
	token := request.URL.Query().Get(accessLinkTokenQuery)

	claims, err := handler.auth.config.Grants.Verify(token)
	if err != nil || !claims.Authorizes(namespace, name) {
		setNoStore(writer)
		writeError(
			writer,
			http.StatusForbidden,
			"ACCESS_LINK_INVALID",
			"This access link is invalid or has expired",
		)
		return
	}

	// The cookie is scoped to the bare path; the redirect additionally carries
	// the query that points the KasmVNC client's WebSocket at this prefix.
	sessionPath := kasmv1alpha1.PortalDesktopPath(namespace, name)
	destination := kasmv1alpha1.PortalDesktopPathWithQuery(namespace, name)
	http.SetCookie(writer, &http.Cookie{
		Name:  handler.auth.config.grantCookieName(),
		Value: token,
		// Scoping the cookie to one workspace is what keeps grants isolated
		// and lets one browser hold several sessions at once.
		Path:     sessionPath,
		Expires:  claims.ExpiresAt,
		MaxAge:   int(time.Until(claims.ExpiresAt).Seconds()),
		Secure:   handler.auth.config.cookieSecure(),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	setNoStore(writer)
	http.Redirect(writer, request, destination, http.StatusFound)
}

// issue mints a signed access link for one workspace.
func (handler portalHandler) issue(writer http.ResponseWriter, request *http.Request) {
	namespace := chi.URLParam(request, "namespace")
	name := chi.URLParam(request, "name")

	var payload accessLinkRequest
	if request.Body != nil {
		_ = json.NewDecoder(request.Body).Decode(&payload)
	}

	portal := portalSettings(request, handler.auth.config)
	link, err := handler.buildAccessLink(portal, namespace, name, payload.Subject)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "INTERNAL_ERROR", "Could not issue an access link")
		return
	}
	handler.recordAccessLink(request, link)
	setNoStore(writer)
	writeSuccess(writer, http.StatusOK, link)
}

// portalSettings reads the portal configuration from the cluster so the base
// URL, link lifetime and session-sharing policy stay a single source of truth
// in KasmClusterConfig rather than being frozen into the deployment's
// environment.
func portalSettings(request *http.Request, config Config) kasmv1alpha1.PortalConfig {
	if config.Operations == nil {
		return kasmv1alpha1.PortalConfig{}
	}
	settings, err := config.Operations.GetSettings(request.Context())
	if err != nil || settings == nil {
		return kasmv1alpha1.PortalConfig{}
	}
	return settings.Spec.Portal
}

// issueBatch mints links for many workspaces in one call so an operator can
// hand out a hundred desktops without a hundred round trips.
func (handler portalHandler) issueBatch(writer http.ResponseWriter, request *http.Request) {
	var payload batchAccessLinkRequest
	if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
		writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "Malformed request body")
		return
	}
	if len(payload.Workspaces) == 0 {
		writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "At least one workspace is required")
		return
	}
	if len(payload.Workspaces) > maxAccessLinkBatchItems {
		writeError(
			writer,
			http.StatusBadRequest,
			"INVALID_REQUEST",
			"Too many workspaces in one request",
		)
		return
	}

	portal := portalSettings(request, handler.auth.config)
	links := make([]accessLink, 0, len(payload.Workspaces))
	for _, target := range payload.Workspaces {
		link, err := handler.buildAccessLink(portal, target.Namespace, target.Name, payload.Subject)
		if err != nil {
			writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "Invalid workspace reference")
			return
		}
		links = append(links, link)
		handler.recordAccessLink(request, link)
	}
	setNoStore(writer)
	writeSuccess(writer, http.StatusOK, links)
}

// recordAccessLink is best effort. The link has already been minted and is
// valid whether or not the bookkeeping write lands, so a failure must not turn
// a successful request into an error.
func (handler portalHandler) recordAccessLink(request *http.Request, link accessLink) {
	recorder, ok := handler.auth.config.Workspaces.(AccessLinkRecorder)
	if !ok {
		return
	}
	_ = recorder.RecordAccessLink(request.Context(), link.Namespace, link.Name, link.ExpiresAt)
}

func (handler portalHandler) buildAccessLink(
	portal kasmv1alpha1.PortalConfig,
	namespace string,
	name string,
	subject string,
) (accessLink, error) {
	var ttl time.Duration
	if portal.AccessLinkTTL != nil {
		ttl = portal.AccessLinkTTL.Duration
	}
	token, claims, err := handler.auth.config.Grants.New(namespace, name, subject, ttl)
	if err != nil {
		return accessLink{}, err
	}
	return accessLink{
		Namespace: namespace,
		Name:      name,
		URL:       accessLinkURL(portal.BaseURL, namespace, name, token),
		ExpiresAt: claims.ExpiresAt,
	}, nil
}

// accessLinkURL renders the link an end user opens. A relative URL is returned
// when the portal base URL is not configured, so the link still works when
// opened from the console itself.
func accessLinkURL(baseURL string, namespace string, name string, token string) string {
	path := kasmv1alpha1.PortalAccessPrefix + "/" + namespace + "/" + name +
		"?" + accessLinkTokenQuery + "=" + url.QueryEscape(token)
	return strings.TrimRight(strings.TrimSpace(baseURL), "/") + path
}

func (config Config) grantCookieName() string {
	if config.InsecureCookies {
		return grantCookieName
	}
	// The __Host- prefix used for session cookies requires Path=/, which would
	// defeat per-workspace scoping; __Secure- carries the same protection
	// against non-TLS origins without that constraint.
	return secureGrantCookieName
}

// desktopHolderCookieName names the per-browser occupancy identifier. Scoped
// per workspace for the same reason as the grant cookie, so it cannot carry the
// __Host- prefix either.
func (config Config) desktopHolderCookieName() string {
	if config.InsecureCookies {
		return desktopHolderCookieName
	}
	return secureDesktopHolderCookieName
}
