package server

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"wellspiking.ai/platform/kasm-manager/internal/platform"
)

const (
	operatorCookieName       = "kasm_operator"
	secureOperatorCookieName = "__Secure-kasm_operator"
	// OperatorPrefix is where a coordinator's console lives. Kept separate from
	// both the admin console and the desktop prefix so it can be exposed, or
	// not, independently of either.
	OperatorPrefix = "/ops"
)

type operatorHandler struct {
	auth     authHandler
	sessions DesktopSessionLister
}

// operatorDesktop is the whole view a coordinator gets of one desktop.
//
// No URL, no credentials, no access link: this person restarts desktops and
// sees whether anyone is on them. Handing them a way to open somebody else's
// session is a different, larger decision than the one being made here.
type operatorDesktop struct {
	Name  string `json:"name"`
	Phase string `json:"phase,omitempty"`
	InUse bool   `json:"inUse"`
	// ClientIP tells a coordinator which colleague is on a desktop, which is
	// otherwise only answerable by asking the room.
	ClientIP  string    `json:"clientIp,omitempty"`
	StartedAt time.Time `json:"startedAt,omitempty"`
}

// redeem exchanges a signed operator link for a namespace-scoped cookie.
func (handler operatorHandler) redeem(writer http.ResponseWriter, request *http.Request) {
	namespace := chi.URLParam(request, "namespace")
	token := request.URL.Query().Get(accessLinkTokenQuery)

	claims, err := handler.auth.config.Operators.Verify(token)
	if err != nil || !claims.Authorizes(namespace) {
		setNoStore(writer)
		writeSessionExpiredPage(writer)
		return
	}

	http.SetCookie(writer, &http.Cookie{
		Name:     handler.auth.config.operatorCookieName(),
		Value:    token,
		Path:     OperatorPrefix + "/" + namespace + "/",
		Expires:  claims.ExpiresAt,
		MaxAge:   int(time.Until(claims.ExpiresAt).Seconds()),
		Secure:   handler.auth.config.cookieSecure(),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	setNoStore(writer)
	http.Redirect(writer, request, OperatorPrefix+"/"+namespace+"/", http.StatusFound)
}

func (handler operatorHandler) page(writer http.ResponseWriter, request *http.Request) {
	if !handler.authorize(request, chi.URLParam(request, "namespace")) {
		// Not "expired": this is nearly always somebody opening the bare path in
		// a browser that never redeemed the link. Saying the link expired sends
		// them to ask for a new one when the one they have is fine.
		writeOperatorLinkRequiredPage(writer)
		return
	}
	writeOperatorConsolePage(writer)
}

// list reports every desktop in the namespace and whether somebody is on it.
func (handler operatorHandler) list(writer http.ResponseWriter, request *http.Request) {
	namespace := chi.URLParam(request, "namespace")
	if !handler.authorize(request, namespace) {
		writeError(writer, http.StatusForbidden, "FORBIDDEN", "This management link is no longer valid")
		return
	}
	workspaces, err := handler.auth.config.Workspaces.List(
		request.Context(),
		platform.WorkspaceFilter{Namespace: namespace},
	)
	if err != nil {
		writePlatformError(writer, err)
		return
	}

	sessions := map[string]platform.DesktopSession{}
	if handler.sessions != nil {
		if live, err := handler.sessions.List(request.Context()); err == nil {
			sessions = live
		}
	}

	desktops := make([]operatorDesktop, 0, len(workspaces))
	for _, workspace := range workspaces {
		desktop := operatorDesktop{
			Name:  workspace.Name,
			Phase: string(workspace.Phase),
		}
		if session, ok := sessions[workspace.Namespace+"/"+workspace.Name]; ok {
			desktop.InUse = true
			desktop.StartedAt = session.StartedAt
			desktop.ClientIP = session.ClientIP
		}
		desktops = append(desktops, desktop)
	}
	setNoStore(writer)
	writeSuccess(writer, http.StatusOK, desktops)
}

// restart power-cycles one desktop. It is the only write an operator can make.
func (handler operatorHandler) restart(writer http.ResponseWriter, request *http.Request) {
	namespace := chi.URLParam(request, "namespace")
	name := chi.URLParam(request, "name")
	if !handler.authorize(request, namespace) {
		writeError(writer, http.StatusForbidden, "FORBIDDEN", "This management link is no longer valid")
		return
	}
	// The custom header cannot be set by a cross-site form post, so a link
	// somebody is tricked into clicking cannot restart a desktop. The operator
	// page always sends it.
	if request.Header.Get("X-Requested-With") == "" {
		writeError(writer, http.StatusForbidden, "FORBIDDEN", "Missing request marker")
		return
	}
	if _, err := handler.auth.config.Workspaces.Action(
		request.Context(),
		namespace,
		name,
		platform.ActionRequest{Action: "restart"},
	); err != nil {
		writePlatformError(writer, err)
		return
	}
	setNoStore(writer)
	writeSuccess(writer, http.StatusOK, map[string]string{"name": name, "action": "restart"})
}

// authorize accepts an operator token for this namespace, or an administrator
// session. It never accepts a desktop grant: those authorise viewing one
// desktop, not restarting a room full of them.
func (handler operatorHandler) authorize(request *http.Request, namespace string) bool {
	if handler.auth.config.Operators == nil || namespace == "" {
		return false
	}
	if _, _, err := handler.auth.authenticate(request); err == nil {
		return true
	}
	cookie, err := request.Cookie(handler.auth.config.operatorCookieName())
	if err != nil || cookie.Value == "" {
		return false
	}
	claims, err := handler.auth.config.Operators.Verify(cookie.Value)
	if err != nil {
		return false
	}
	return claims.Authorizes(namespace)
}

func (config Config) operatorCookieName() string {
	if config.InsecureCookies {
		return operatorCookieName
	}
	return secureOperatorCookieName
}
