package metrics

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

func TestCollectorsExposeBoundedOperationalMetrics(t *testing.T) {
	collectors := NewCollectors()
	registry := prometheus.NewRegistry()
	collectors.MustRegister(registry)

	collectors.ObserveAPIRequest("GET", "/api/workspaces", httpStatusClass(202), 25*time.Millisecond)
	collectors.RecordLoginFailure("invalid_credentials")
	collectors.RecordReconcile("success", 50*time.Millisecond)
	collectors.SetWorkspacePhase("Running", 2)

	names := map[string]bool{}
	families, err := registry.Gather()
	if err != nil {
		t.Fatalf("Gather() error = %v", err)
	}
	for _, family := range families {
		names[family.GetName()] = true
		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				if label.GetName() == "workspace" ||
					label.GetName() == "username" ||
					label.GetName() == "request_id" ||
					label.GetName() == "error" {
					t.Fatalf("unbounded/sensitive label found on %s: %s", family.GetName(), label.GetName())
				}
			}
		}
	}
	for _, name := range []string{
		"kasm_manager_api_requests_total",
		"kasm_manager_api_request_duration_seconds",
		"kasm_manager_login_failures_total",
		"kasm_manager_reconcile_total",
		"kasm_manager_reconcile_duration_seconds",
		"kasm_manager_workspace_phase_total",
	} {
		if !names[name] {
			t.Fatalf("metric %s missing; got %v", name, names)
		}
	}
}
