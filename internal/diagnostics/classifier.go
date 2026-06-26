package diagnostics

import (
	"strings"

	corev1 "k8s.io/api/core/v1"
)

type Severity string

const (
	SeverityInfo    Severity = "info"
	SeverityWarning Severity = "warning"
	SeverityError   Severity = "error"
)

type Finding struct {
	Code       string   `json:"code"`
	Severity   Severity `json:"severity"`
	Title      string   `json:"title"`
	Detail     string   `json:"detail"`
	Suggestion string   `json:"suggestion,omitempty"`
}

func ClassifyEvent(event corev1.Event) Finding {
	message := strings.ToLower(event.Reason + " " + event.Message)
	switch {
	case strings.Contains(message, "insufficient nvidia.com/gpu"):
		return finding(
			"GPU_INSUFFICIENT",
			SeverityError,
			"GPU capacity is unavailable",
			event.Message,
			"Reduce the GPU request or schedule the workspace on a GPU node with free capacity.",
		)
	case strings.Contains(message, "imagepullbackoff"),
		strings.Contains(message, "errimagepull"),
		strings.Contains(message, "failed to pull image"):
		return finding(
			"IMAGE_PULL_FAILED",
			SeverityError,
			"Container image could not be pulled",
			event.Message,
			"Verify the image reference, registry connectivity, and image pull Secret.",
		)
	case strings.Contains(message, "unbound immediate persistentvolumeclaims"),
		strings.Contains(message, "persistentvolumeclaim") && strings.Contains(message, "pending"):
		return finding(
			"PVC_PENDING",
			SeverityError,
			"Persistent storage is pending",
			event.Message,
			"Verify the ebs-ssd StorageClass, quota, zone, and CSI driver status.",
		)
	case strings.Contains(message, "untolerated taint"):
		return finding(
			"TAINT_MISMATCH",
			SeverityWarning,
			"Node taints are not tolerated",
			event.Message,
			"Add the required toleration or choose a compatible node pool.",
		)
	case strings.Contains(message, "node affinity/selector"),
		strings.Contains(message, "didn't match pod's node selector"):
		return finding(
			"NODE_SELECTOR_MISMATCH",
			SeverityWarning,
			"No node matches the scheduling rules",
			event.Message,
			"Review nodeSelector and affinity settings against current node labels.",
		)
	case strings.Contains(message, "port is already allocated"),
		strings.Contains(message, "provided port is already allocated"):
		return finding(
			"NODEPORT_CONFLICT",
			SeverityError,
			"NodePort is already allocated",
			event.Message,
			"Choose automatic NodePort allocation or select a free port.",
		)
	case strings.Contains(message, "secret") && strings.Contains(message, "not found"):
		return finding(
			"TLS_SECRET_MISSING",
			SeverityWarning,
			"Referenced Secret is missing",
			event.Message,
			"Create the TLS or image pull Secret in the workspace namespace.",
		)
	case strings.Contains(message, "probe failed"),
		strings.Contains(message, "unhealthy"):
		return finding(
			"PROBE_FAILED",
			SeverityError,
			"Workspace health probe is failing",
			event.Message,
			"Inspect the Kasm process logs and verify that the web and VNC processes are running.",
		)
	default:
		return finding(
			"UNCLASSIFIED",
			SeverityInfo,
			event.Reason,
			event.Message,
			"",
		)
	}
}

func finding(
	code string,
	severity Severity,
	title string,
	detail string,
	suggestion string,
) Finding {
	return Finding{
		Code:       code,
		Severity:   severity,
		Title:      title,
		Detail:     detail,
		Suggestion: suggestion,
	}
}
