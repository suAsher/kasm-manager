package server

import (
	"testing"

	"wellspiking.ai/platform/kasm-manager/internal/platform"
)

func TestConfigFromEnvironmentRequiresSecrets(t *testing.T) {
	_, _, err := ConfigFromEnvironment(func(string) string { return "" }, nil)
	if err == nil {
		t.Fatal("missing environment was accepted")
	}
}

func TestConfigFromEnvironmentBuildsHardenedDefaults(t *testing.T) {
	values := map[string]string{
		"ADMIN_USERNAME":      "admin",
		"ADMIN_PASSWORD_HASH": "$argon2id$v=19$m=65536,t=3,p=2$c2FsdHNhbHQ$ZmFrZWhhc2g",
		"SESSION_SIGNING_KEY": "01234567890123456789012345678901",
		"HTTP_BIND_ADDRESS":   ":9090",
	}
	config, address, err := ConfigFromEnvironment(func(key string) string {
		return values[key]
	}, &platform.WorkspaceManager{})
	if err != nil {
		t.Fatalf("ConfigFromEnvironment() error = %v", err)
	}
	if address != ":9090" ||
		config.AdminUsername != "admin" ||
		config.Sessions == nil ||
		config.CSRF == nil ||
		config.LoginLimiter == nil ||
		config.Operations == nil {
		t.Fatalf("runtime config = %#v address=%q", config, address)
	}
}
