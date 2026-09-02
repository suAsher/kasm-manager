package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"
	"time"

	"wellspiking.ai/platform/kasm-manager/internal/builders"
	"wellspiking.ai/platform/kasm-manager/internal/platform"
	"wellspiking.ai/platform/kasm-manager/internal/security"
)

// defaultAccessLinkTTL applies when KasmClusterConfig does not set one.
//
// Long by design: handing a hundred people a new link on a schedule is not an
// operable workflow. The proxy slides a grant while the desktop is in use, so
// this bound only bites on desktops nobody has opened for a month.
const defaultAccessLinkTTL = 30 * 24 * time.Hour

// defaultOperatorLinkTTL matches the desktop link default.
//
// It was initially shorter, on the reasoning that a management link is more
// powerful and should be renewed more often. In practice that just meant the
// coordinator's link died every week with no self-service way to replace it,
// which pushes people towards keeping a spare rather than renewing. The bound
// that actually limits exposure is maxOperatorLinkTTL plus the ability to
// issue a short-lived link when the situation calls for one.
const defaultOperatorLinkTTL = 30 * 24 * time.Hour

func ConfigFromEnvironment(
	getenv func(string) string,
	workspaces platform.WorkspaceService,
) (Config, string, error) {
	if getenv == nil {
		return Config{}, "", fmt.Errorf("environment reader is required")
	}
	username := strings.TrimSpace(getenv("ADMIN_USERNAME"))
	passwordHash := strings.TrimSpace(getenv("ADMIN_PASSWORD_HASH"))
	sessionKey := []byte(getenv("SESSION_SIGNING_KEY"))
	if username == "" || passwordHash == "" || len(sessionKey) < 32 {
		return Config{}, "", fmt.Errorf(
			"ADMIN_USERNAME, ADMIN_PASSWORD_HASH, and a 32-byte SESSION_SIGNING_KEY are required",
		)
	}
	address := strings.TrimSpace(getenv("HTTP_BIND_ADDRESS"))
	if address == "" {
		address = ":8080"
	}
	consoleAddress := strings.TrimSpace(getenv("CONSOLE_BIND_ADDRESS"))
	if consoleAddress != "" && consoleAddress == address {
		return Config{}, "", fmt.Errorf(
			"CONSOLE_BIND_ADDRESS must differ from HTTP_BIND_ADDRESS",
		)
	}
	certFile := strings.TrimSpace(getenv("TLS_CERT_FILE"))
	keyFile := strings.TrimSpace(getenv("TLS_KEY_FILE"))
	if (certFile == "") != (keyFile == "") {
		return Config{}, "", fmt.Errorf("TLS_CERT_FILE and TLS_KEY_FILE must be set together")
	}
	insecureCookies, err := insecureCookiesFromEnvironment(getenv)
	if err != nil {
		return Config{}, "", err
	}
	csrfKey := deriveRuntimeKey(sessionKey, "kasm-manager/csrf/v1")
	// Grants are signed with a key derived from, but not equal to, the session
	// key so a session token can never be replayed as a workspace grant.
	grantKey := deriveRuntimeKey(sessionKey, "kasm-manager/workspace-grant/v1")
	// Distinct again for operator links: a desktop grant must never be
	// replayable as authority to restart a namespace, nor the reverse.
	operatorKey := deriveRuntimeKey(sessionKey, "kasm-manager/operator-grant/v1")
	config := Config{
		AdminUsername:   username,
		PasswordHash:    passwordHash,
		InsecureCookies: insecureCookies,
		Sessions: security.NewSessionManager(
			sessionKey,
			15*time.Minute,
			8*time.Hour,
			time.Now,
		),
		CSRF: security.NewCSRFManager(csrfKey),
		LoginLimiter: security.NewLoginLimiter(
			5,
			15*time.Minute,
			15*time.Minute,
			time.Now,
		),
		Workspaces:          workspaces,
		ManagerNamespace:    strings.TrimSpace(getenv("POD_NAMESPACE")),
		PermissionInitImage: builders.PermissionImageOrDefault(getenv("PERMISSION_INIT_IMAGE")),
		TLSCertFile:         certFile,
		TLSKeyFile:          keyFile,
		ConsoleBindAddress:  consoleAddress,
		Grants: security.NewGrantManager(
			grantKey,
			defaultAccessLinkTTL,
			time.Now,
		),
		Operators: security.NewOperatorManager(
			operatorKey,
			defaultOperatorLinkTTL,
			time.Now,
		),
	}
	if operations, ok := workspaces.(platform.OperationsService); ok {
		config.Operations = operations
	}
	if resolver, ok := workspaces.(WorkspaceRouteResolver); ok {
		config.Routes = resolver
	}
	return config, address, nil
}

func insecureCookiesFromEnvironment(getenv func(string) string) (bool, error) {
	if value := strings.TrimSpace(getenv("COOKIE_SECURE")); value != "" {
		secure, err := strconv.ParseBool(value)
		if err != nil {
			return false, fmt.Errorf("COOKIE_SECURE must be true or false")
		}
		return !secure, nil
	}
	if value := strings.TrimSpace(getenv("INSECURE_COOKIES")); value != "" {
		insecure, err := strconv.ParseBool(value)
		if err != nil {
			return false, fmt.Errorf("INSECURE_COOKIES must be true or false")
		}
		return insecure, nil
	}
	return false, nil
}

func deriveRuntimeKey(key []byte, label string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(label))
	return mac.Sum(nil)
}
