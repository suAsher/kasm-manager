package platform

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func nodeWith(name string, conditions ...corev1.NodeCondition) *corev1.Node {
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Status:     corev1.NodeStatus{Conditions: conditions},
	}
}

func condition(
	kind corev1.NodeConditionType,
	status corev1.ConditionStatus,
	message string,
) corev1.NodeCondition {
	return corev1.NodeCondition{
		Type:               kind,
		Status:             status,
		Message:            message,
		LastTransitionTime: metav1.NewTime(time.Date(2026, 8, 26, 3, 0, 0, 0, time.UTC)),
	}
}

func nodeManager(t *testing.T, nodes ...*corev1.Node) *WorkspaceManager {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatalf("add core scheme: %v", err)
	}
	builder := fake.NewClientBuilder().WithScheme(scheme)
	for _, node := range nodes {
		builder = builder.WithObjects(node)
	}
	return &WorkspaceManager{Client: builder.Build()}
}

func TestNodeAlertsReportsDiskPressureAsCritical(t *testing.T) {
	// Arrange: this exact condition evicted a room's worth of desktops while
	// nothing in the console said a word about it.
	manager := nodeManager(t, nodeWith(
		"gpu-1",
		condition(corev1.NodeReady, corev1.ConditionTrue, ""),
		condition(corev1.NodeDiskPressure, corev1.ConditionTrue, "kubelet has disk pressure"),
	))

	// Act
	alerts, err := manager.NodeAlerts(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("NodeAlerts() error = %v", err)
	}
	if len(alerts) != 1 {
		t.Fatalf("alerts = %d, want 1: %+v", len(alerts), alerts)
	}
	if alerts[0].Severity != NodeAlertCritical {
		t.Fatalf("severity = %q, want critical: disk pressure evicts running pods", alerts[0].Severity)
	}
	if alerts[0].Node != "gpu-1" || alerts[0].Condition != "DiskPressure" {
		t.Fatalf("alert = %+v, want it to name the node and condition", alerts[0])
	}
	if alerts[0].Message != "kubelet has disk pressure" {
		t.Fatalf("message = %q, want the kubelet's own wording", alerts[0].Message)
	}
	if alerts[0].Since.IsZero() {
		t.Fatal("alert has no transition time, so nobody can tell whether it is new")
	}
}

func TestNodeAlertsIsEmptyForAHealthyCluster(t *testing.T) {
	// Arrange: the common case has to be distinguishable from a failure, or the
	// banner becomes noise people learn to ignore.
	manager := nodeManager(t,
		nodeWith("gpu-1",
			condition(corev1.NodeReady, corev1.ConditionTrue, ""),
			condition(corev1.NodeDiskPressure, corev1.ConditionFalse, ""),
			condition(corev1.NodeMemoryPressure, corev1.ConditionFalse, ""),
		),
		nodeWith("gpu-2", condition(corev1.NodeReady, corev1.ConditionTrue, "")),
	)

	// Act
	alerts, err := manager.NodeAlerts(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("NodeAlerts() error = %v", err)
	}
	if len(alerts) != 0 {
		t.Fatalf("alerts = %+v, want none", alerts)
	}
}

func TestNodeAlertsFlagsANodeThatIsNotReady(t *testing.T) {
	// Arrange
	manager := nodeManager(t, nodeWith(
		"gpu-3",
		condition(corev1.NodeReady, corev1.ConditionUnknown, "kubelet stopped posting status"),
	))

	// Act
	alerts, err := manager.NodeAlerts(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("NodeAlerts() error = %v", err)
	}
	if len(alerts) != 1 || alerts[0].Condition != "Ready" {
		t.Fatalf("alerts = %+v, want one Ready alert", alerts)
	}
	if alerts[0].Severity != NodeAlertCritical {
		t.Fatalf("severity = %q, want critical", alerts[0].Severity)
	}
}

func TestNodeAlertsPutsTheWorstFirst(t *testing.T) {
	// Arrange: whoever opens the console should meet the thing costing people
	// their sessions before the thing that merely might.
	manager := nodeManager(t,
		nodeWith("gpu-a",
			condition(corev1.NodeReady, corev1.ConditionTrue, ""),
			condition(corev1.NodeMemoryPressure, corev1.ConditionTrue, "memory is tight"),
		),
		nodeWith("gpu-b",
			condition(corev1.NodeReady, corev1.ConditionTrue, ""),
			condition(corev1.NodeDiskPressure, corev1.ConditionTrue, "disk is full"),
		),
	)

	// Act
	alerts, err := manager.NodeAlerts(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("NodeAlerts() error = %v", err)
	}
	if len(alerts) != 2 {
		t.Fatalf("alerts = %d, want 2", len(alerts))
	}
	if alerts[0].Severity != NodeAlertCritical {
		t.Fatalf("first alert = %+v, want the critical one", alerts[0])
	}
}
