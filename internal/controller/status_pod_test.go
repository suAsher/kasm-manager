package controller

import (
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func pod(name string, ready bool, terminating bool) corev1.Pod {
	item := corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name}}
	if terminating {
		now := metav1.NewTime(time.Now())
		item.DeletionTimestamp = &now
		item.Finalizers = []string{"kubernetes"}
	}
	status := corev1.ConditionFalse
	if ready {
		status = corev1.ConditionTrue
	}
	item.Status.Conditions = []corev1.PodCondition{
		{Type: corev1.PodReady, Status: status},
	}
	return item
}

// TestCurrentPodIgnoresTheOutgoingPod reproduces a workspace that served
// traffic while the console showed it as still being created.
//
// A Recreate rollout leaves the outgoing pod listed alongside the incoming one
// and List order is not defined. Reading whichever came first meant a
// terminating pod could decide the reported phase, and since pods do not
// trigger a reconcile on their own the wrong phase never corrected itself.
func TestCurrentPodIgnoresTheOutgoingPod(t *testing.T) {
	// Arrange: the terminating pod is listed first, as it was in production.
	pods := []corev1.Pod{
		pod("workspace-old", false, true),
		pod("workspace-new", true, false),
	}

	// Act
	selected := currentPod(pods)

	// Assert
	if selected == nil {
		t.Fatal("no pod selected while a ready pod exists")
	}
	if selected.Name != "workspace-new" {
		t.Fatalf("selected %q, want the ready pod workspace-new", selected.Name)
	}
}

func TestCurrentPodPrefersAReadyPod(t *testing.T) {
	// Arrange
	pods := []corev1.Pod{
		pod("workspace-pending", false, false),
		pod("workspace-ready", true, false),
	}

	// Act
	selected := currentPod(pods)

	// Assert
	if selected == nil || selected.Name != "workspace-ready" {
		t.Fatalf("selected %v, want workspace-ready", selected)
	}
}

func TestCurrentPodFallsBackToAStartingPod(t *testing.T) {
	// Arrange: during a genuine start there is only a not-yet-ready pod, and the
	// status still needs its name and node.
	pods := []corev1.Pod{pod("workspace-starting", false, false)}

	// Act
	selected := currentPod(pods)

	// Assert
	if selected == nil || selected.Name != "workspace-starting" {
		t.Fatalf("selected %v, want workspace-starting", selected)
	}
}

func TestCurrentPodIgnoresAWorkspaceThatIsOnlyTerminating(t *testing.T) {
	// Arrange: nothing is serving, so nothing should be reported as serving.
	pods := []corev1.Pod{pod("workspace-old", true, true)}

	// Act
	selected := currentPod(pods)

	// Assert
	if selected != nil {
		t.Fatalf("selected %q, want no pod: it is on its way out", selected.Name)
	}
}
