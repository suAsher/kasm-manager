package server

import (
	"testing"

	"wellspiking.ai/platform/kasm-manager/internal/builders"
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
		config.InsecureCookies ||
		config.Sessions == nil ||
		config.CSRF == nil ||
		config.LoginLimiter == nil ||
		config.PermissionInitImage != builders.DefaultPermissionImage ||
		config.Operations == nil {
		t.Fatalf("runtime config = %#v address=%q", config, address)
	}
}

func TestConfigFromEnvironmentUsesCustomPermissionInitImage(t *testing.T) {
	values := map[string]string{
		"ADMIN_USERNAME":        "admin",
		"ADMIN_PASSWORD_HASH":   "$argon2id$v=19$m=65536,t=3,p=2$c2FsdHNhbHQ$ZmFrZWhhc2g",
		"SESSION_SIGNING_KEY":   "01234567890123456789012345678901",
		"PERMISSION_INIT_IMAGE": "harbor.example.com/library/busybox:1.36",
	}
	config, _, err := ConfigFromEnvironment(func(key string) string {
		return values[key]
	}, nil)
	if err != nil {
		t.Fatalf("ConfigFromEnvironment() error = %v", err)
	}
	if config.PermissionInitImage != "harbor.example.com/library/busybox:1.36" {
		t.Fatalf("permission init image = %q", config.PermissionInitImage)
	}
}

func TestConfigFromEnvironmentCanDisableSecureCookiesForHTTP(t *testing.T) {
	values := map[string]string{
		"ADMIN_USERNAME":      "admin",
		"ADMIN_PASSWORD_HASH": "$argon2id$v=19$m=65536,t=3,p=2$c2FsdHNhbHQ$ZmFrZWhhc2g",
		"SESSION_SIGNING_KEY": "01234567890123456789012345678901",
		"COOKIE_SECURE":       "false",
	}
	config, _, err := ConfigFromEnvironment(func(key string) string {
		return values[key]
	}, nil)
	if err != nil {
		t.Fatalf("ConfigFromEnvironment() error = %v", err)
	}
	if !config.InsecureCookies {
		t.Fatal("COOKIE_SECURE=false did not enable plain HTTP cookie mode")
	}
}
