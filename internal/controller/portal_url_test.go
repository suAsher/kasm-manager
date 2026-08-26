package controller

import (
	"testing"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

func TestPortalWorkspaceURL(t *testing.T) {
	tests := []struct {
		name      string
		baseURL   string
		namespace string
		workspace string
		want      string
	}{
		{
			name:      "builds a trailing-slash desktop path",
			baseURL:   "https://118.196.147.103",
			namespace: "test",
			workspace: "brower-1",
			want:      "https://118.196.147.103/desktop/test/brower-1/?path=desktop/test/brower-1/websockify",
		},
		{
			name:      "tolerates a trailing slash on the base URL",
			baseURL:   "https://portal.example.com/",
			namespace: "team-a",
			workspace: "browser-1",
			want:      "https://portal.example.com/desktop/team-a/browser-1/?path=desktop/team-a/browser-1/websockify",
		},
		{
			name:      "returns empty when the portal is not configured",
			baseURL:   "  ",
			namespace: "test",
			workspace: "brower-1",
			want:      "",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := portalWorkspaceURL(
				kasmv1alpha1.PortalConfig{BaseURL: test.baseURL},
				test.namespace,
				test.workspace,
			)
			if got != test.want {
				t.Fatalf("portalWorkspaceURL() = %q, want %q", got, test.want)
			}
		})
	}
}
