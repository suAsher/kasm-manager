package diagnostics

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
)

func TestClassifyEvent(t *testing.T) {
	tests := []struct {
		name     string
		event    corev1.Event
		want     string
		severity Severity
	}{
		{
			name: "insufficient GPU",
			event: corev1.Event{
				Reason:  "FailedScheduling",
				Message: "0/3 nodes are available: 3 Insufficient nvidia.com/gpu.",
			},
			want:     "GPU_INSUFFICIENT",
			severity: SeverityError,
		},
		{
			name: "image pull",
			event: corev1.Event{
				Reason:  "Failed",
				Message: "Error: ImagePullBackOff",
			},
			want:     "IMAGE_PULL_FAILED",
			severity: SeverityError,
		},
		{
			name: "PVC pending",
			event: corev1.Event{
				Reason:  "FailedScheduling",
				Message: "pod has unbound immediate PersistentVolumeClaims",
			},
			want:     "PVC_PENDING",
			severity: SeverityError,
		},
		{
			name: "taint mismatch",
			event: corev1.Event{
				Reason:  "FailedScheduling",
				Message: "node(s) had untolerated taint {gpu: true}",
			},
			want:     "TAINT_MISMATCH",
			severity: SeverityWarning,
		},
		{
			name: "selector mismatch",
			event: corev1.Event{
				Reason:  "FailedScheduling",
				Message: "node(s) didn't match Pod's node affinity/selector",
			},
			want:     "NODE_SELECTOR_MISMATCH",
			severity: SeverityWarning,
		},
		{
			name: "node port conflict",
			event: corev1.Event{
				Reason:  "FailedCreate",
				Message: "provided port is already allocated",
			},
			want:     "NODEPORT_CONFLICT",
			severity: SeverityError,
		},
		{
			name: "missing TLS secret",
			event: corev1.Event{
				Reason:  "Sync",
				Message: `secret "workspace-tls" not found`,
			},
			want:     "TLS_SECRET_MISSING",
			severity: SeverityWarning,
		},
		{
			name: "probe failure",
			event: corev1.Event{
				Reason:  "Unhealthy",
				Message: "Liveness probe failed: connection refused",
			},
			want:     "PROBE_FAILED",
			severity: SeverityError,
		},
		{
			name: "unknown",
			event: corev1.Event{
				Reason:  "Pulled",
				Message: "Container image already present",
			},
			want:     "UNCLASSIFIED",
			severity: SeverityInfo,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := ClassifyEvent(test.event)
			if got.Code != test.want || got.Severity != test.severity {
				t.Fatalf("result = %#v", got)
			}
		})
	}
}
