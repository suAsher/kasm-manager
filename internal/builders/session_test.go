package builders

import (
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

func TestSessionPolicyBecomesXvncOptions(t *testing.T) {
	tests := []struct {
		name   string
		policy kasmv1alpha1.SessionPolicy
		want   string
	}{
		{name: "default leaves the image alone", want: ""},
		{
			name: "exclusive refuses a second viewer",
			// Exclusivity is enforced by the portal proxy, not by Xvnc: see
			// sessionVNCOptions. Emitting -NeverShared=1 here would let a
			// leaked client slot lock a desktop out permanently.
			policy: kasmv1alpha1.SessionPolicy{Exclusive: true},
			want:   "",
		},
		{
			name: "idle timeout is expressed in seconds",
			policy: kasmv1alpha1.SessionPolicy{
				IdleTimeout: &metav1.Duration{Duration: 30 * time.Minute},
			},
			want: "-IdleTimeout=1800",
		},
		{
			name: "both together",
			policy: kasmv1alpha1.SessionPolicy{
				Exclusive:   true,
				IdleTimeout: &metav1.Duration{Duration: time.Hour},
			},
			want: "-IdleTimeout=3600",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := sessionVNCOptions(test.policy); got != test.want {
				t.Fatalf("sessionVNCOptions() = %q, want %q", got, test.want)
			}
		})
	}
}

// TestWorkspaceEnvironmentOverridesSessionPolicy: the platform default must be
// overridable per workspace, for the odd desktop that genuinely needs shared
// viewing.
func TestWorkspaceEnvironmentOverridesSessionPolicy(t *testing.T) {
	// Arrange
	workspace := fixtureWorkspace()
	workspace.Spec.Env = []corev1.EnvVar{{Name: "VNCOPTIONS", Value: "-AlwaysShared=1"}}

	// Act
	deployment := BuildDeploymentWithOptions(
		workspace,
		"browser-1-credentials",
		"",
		DeploymentOptions{Session: kasmv1alpha1.SessionPolicy{Exclusive: true}},
	)
	container := deployment.Spec.Template.Spec.Containers[0]

	// Assert
	if got := environmentValue(container.Env, "VNCOPTIONS"); got != "-AlwaysShared=1" {
		t.Fatalf("VNCOPTIONS = %q, want the workspace override", got)
	}
}

// TestExclusivePolicyDoesNotSetNeverShared guards a decision that looks wrong
// at a glance and so invites being "fixed" back.
//
// Exclusivity is real, but it is enforced by the portal proxy's lease rather
// than by Xvnc. Setting -NeverShared=1 here would reintroduce the production
// failure it was removed for: Xvnc leaks client slots, and with NeverShared a
// leaked slot refuses every subsequent visitor forever, recoverable only by
// restarting the pod.
func TestExclusivePolicyDoesNotSetNeverShared(t *testing.T) {
	// Arrange
	workspace := fixtureWorkspace()

	// Act
	deployment := BuildDeploymentWithOptions(
		workspace,
		"browser-1-credentials",
		"",
		DeploymentOptions{Session: kasmv1alpha1.SessionPolicy{Exclusive: true}},
	)
	container := deployment.Spec.Template.Spec.Containers[0]

	// Assert
	if got := environmentValue(container.Env, "VNCOPTIONS"); strings.Contains(got, "NeverShared") {
		t.Fatalf("VNCOPTIONS = %q, want no NeverShared: exclusivity belongs to the proxy", got)
	}
}
