package server

import (
	"strings"
	"testing"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

// TestPortalDesktopPathOverridesTheClientWebSocketPath pins the query that
// makes KasmVNC dial the proxied endpoint. The client builds its WebSocket URL
// from its own settings, not from the page location, so without this override
// it silently dials the origin root and the session never connects even though
// every static asset loads.
func TestPortalDesktopPathOverridesTheClientWebSocketPath(t *testing.T) {
	// Act
	path := kasmv1alpha1.PortalDesktopPath("desktop", "new-test-01-1")
	full := kasmv1alpha1.PortalDesktopPathWithQuery("desktop", "new-test-01-1")

	// Assert
	if path != "/desktop/desktop/new-test-01-1/" {
		t.Fatalf("path = %q", path)
	}
	if !strings.HasSuffix(full, "?path=desktop/desktop/new-test-01-1/websockify") {
		t.Fatalf("full = %q, missing the WebSocket path override", full)
	}
	if !strings.HasPrefix(full, path) {
		t.Fatalf("full = %q must start with the session path %q", full, path)
	}
	// The override is relative to the origin root: a leading slash makes the
	// client build a double-slashed URL that never matches the proxy route.
	if strings.Contains(full, "?path=/") {
		t.Fatalf("full = %q, the path override must not start with a slash", full)
	}
}

// TestPortalDesktopLeavesTheSharedFlagAlone records a measured result: on
// KasmVNC 4.0 an exclusive request is refused ("Server is already in use")
// rather than evicting the previous viewer, so forcing shared=0 would let one
// stale connection lock the real user out.
func TestPortalDesktopLeavesTheSharedFlagAlone(t *testing.T) {
	full := kasmv1alpha1.PortalDesktopPathWithQuery("desktop", "w1")
	if strings.Contains(full, "shared=") {
		t.Fatalf("URL = %q, must not force the shared flag", full)
	}
}
