package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

type operatorLinkHandler struct {
	auth authHandler
}

type operatorLinkRequest struct {
	Subject string `json:"subject,omitempty"`
	// TTLHours issues a shorter-lived link than the configured default, for a
	// contractor or a one-off. Zero means the default; anything above the
	// ceiling is clamped rather than rejected, so a typo cannot mint a link
	// that outlives the people who need it.
	TTLHours int `json:"ttlHours,omitempty"`
}

// maxOperatorLinkTTL is the ceiling regardless of what is configured or asked
// for. A management link restarts other people's sessions and cannot be
// revoked individually — only by rotating the signing key, which invalidates
// every desktop link too. A bounded lifetime is the only revocation there is.
const maxOperatorLinkTTL = 90 * 24 * time.Hour

type operatorLink struct {
	Namespace string    `json:"namespace"`
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// issue mints a management link for one namespace.
func (handler operatorLinkHandler) issue(writer http.ResponseWriter, request *http.Request) {
	namespace := chi.URLParam(request, "namespace")

	var payload operatorLinkRequest
	if request.Body != nil {
		_ = json.NewDecoder(request.Body).Decode(&payload)
	}

	token, claims, err := handler.auth.config.Operators.New(
		namespace,
		payload.Subject,
		operatorLinkTTL(payload.TTLHours, portalSettings(request, handler.auth.config)),
	)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "INTERNAL_ERROR", "Could not issue a management link")
		return
	}
	setNoStore(writer)
	writeSuccess(writer, http.StatusOK, operatorLink{
		Namespace: namespace,
		URL:       operatorLinkURL(portalSettings(request, handler.auth.config).BaseURL, namespace, token),
		ExpiresAt: claims.ExpiresAt,
	})
}

// operatorLinkTTL resolves the lifetime for a link being issued: what the
// caller asked for, else what the cluster configures, else the built-in
// default — always clamped to the ceiling.
func operatorLinkTTL(requestedHours int, portal kasmv1alpha1.PortalConfig) time.Duration {
	requested := time.Duration(requestedHours) * time.Hour
	if requested <= 0 && portal.OperatorLinkTTL != nil {
		requested = portal.OperatorLinkTTL.Duration
	}
	if requested <= 0 {
		return 0 // the manager's own default
	}
	if requested > maxOperatorLinkTTL {
		return maxOperatorLinkTTL
	}
	return requested
}

// operatorLinkURL renders the link a coordinator opens. Relative when no portal
// base URL is configured, so it still works when opened from the console.
func operatorLinkURL(baseURL string, namespace string, token string) string {
	path := OperatorPrefix + "/" + namespace + "?" + accessLinkTokenQuery + "=" + token
	return strings.TrimRight(strings.TrimSpace(baseURL), "/") + path
}
