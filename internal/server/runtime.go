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
	insecureCookies, err := insecureCookiesFromEnvironment(getenv)
	if err != nil {
		return Config{}, "", err
	}
	csrfKey := deriveRuntimeKey(sessionKey, "kasm-manager/csrf/v1")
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
		PermissionInitImage: builders.PermissionImageOrDefault(getenv("PERMISSION_INIT_IMAGE")),
	}
	if operations, ok := workspaces.(platform.OperationsService); ok {
		config.Operations = operations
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
