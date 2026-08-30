package platform

import (
	"context"
	"sort"
	"time"

	corev1 "k8s.io/api/core/v1"
)

// NodeAlert is one thing wrong with one node, in terms an operator can act on.
//
// It exists because of an outage that presented as random disconnections:
// accumulated container images filled the nodes' disks, the kubelet started
// evicting pods, and desktops died under people mid-session. The cluster knew
// exactly what was happening the whole time — it had been reporting DiskPressure
// for hours — but nothing surfaced that where anyone running the service would
// see it. This turns a condition the API server already publishes into something
// the console shows before it costs anyone their work.
type NodeAlert struct {
	Node string `json:"node"`
	// Condition is the Kubernetes node condition behind the alert, kept verbatim
	// so it can be looked up or searched for directly.
	Condition string `json:"condition"`
	Severity  string `json:"severity"`
	Message   string `json:"message,omitempty"`
	// Since is when the condition last changed, which answers "is this new?" —
	// the first question anyone asks on seeing one of these.
	Since time.Time `json:"since,omitempty"`
}

const (
	// NodeAlertCritical means workloads are being harmed right now: the node is
	// evicting pods or has stopped accepting them.
	NodeAlertCritical = "critical"
	// NodeAlertWarning means the node is under strain but still serving.
	NodeAlertWarning = "warning"
)

// nodeAlertConditions maps the conditions worth raising to how bad they are.
//
// Disk and memory pressure are both critical because the kubelet does not wait
// on either: it evicts running pods and refuses new ones, which for this service
// means desktops vanishing out from under the people using them. Memory was
// filed as a warning at first; a node that spent two days rejecting desktops
// with "the node had condition: [MemoryPressure]" settled the question.
var nodeAlertConditions = map[corev1.NodeConditionType]string{
	corev1.NodeDiskPressure:       NodeAlertCritical,
	corev1.NodeMemoryPressure:     NodeAlertCritical,
	corev1.NodePIDPressure:        NodeAlertWarning,
	corev1.NodeNetworkUnavailable: NodeAlertCritical,
}

// NodeAlerts reports every node condition that warrants attention. An empty
// result means the cluster is healthy, which is the common case and is worth
// being able to state positively.
func (manager *WorkspaceManager) NodeAlerts(ctx context.Context) ([]NodeAlert, error) {
	nodes := &corev1.NodeList{}
	if err := manager.Client.List(ctx, nodes); err != nil {
		return nil, mapClientError(err)
	}
	alerts := []NodeAlert{}
	for _, node := range nodes.Items {
		alerts = append(alerts, alertsForNode(node)...)
	}
	// Worst first: an operator scanning this should meet the thing that is
	// actively costing people their sessions before the things that are not.
	sort.SliceStable(alerts, func(left, right int) bool {
		if alerts[left].Severity != alerts[right].Severity {
			return alerts[left].Severity == NodeAlertCritical
		}
		return alerts[left].Node < alerts[right].Node
	})
	return alerts, nil
}

func alertsForNode(node corev1.Node) []NodeAlert {
	alerts := []NodeAlert{}
	for _, condition := range node.Status.Conditions {
		if condition.Type == corev1.NodeReady {
			if condition.Status != corev1.ConditionTrue {
				alerts = append(alerts, NodeAlert{
					Node:      node.Name,
					Condition: string(corev1.NodeReady),
					Severity:  NodeAlertCritical,
					Message:   nodeAlertMessage(condition, "节点未就绪"),
					Since:     condition.LastTransitionTime.Time.UTC(),
				})
			}
			continue
		}
		severity, watched := nodeAlertConditions[condition.Type]
		if !watched || condition.Status != corev1.ConditionTrue {
			continue
		}
		alerts = append(alerts, NodeAlert{
			Node:      node.Name,
			Condition: string(condition.Type),
			Severity:  severity,
			Message:   nodeAlertMessage(condition, string(condition.Type)),
			Since:     condition.LastTransitionTime.Time.UTC(),
		})
	}
	return alerts
}

// nodeAlertMessage prefers the kubelet's own wording, which usually names the
// threshold that was crossed, and falls back to a plain description when the
// condition carries none.
func nodeAlertMessage(condition corev1.NodeCondition, fallback string) string {
	if condition.Message != "" {
		return condition.Message
	}
	if condition.Reason != "" {
		return condition.Reason
	}
	return fallback
}
