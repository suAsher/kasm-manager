package builders

import (
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

// vncOptionsEnv is the hook the Kasm image leaves for extra Xvnc arguments:
// vnc_startup.sh interpolates $VNCOPTIONS into the vncserver command line, so
// session policy can be set without rebuilding the image.
const vncOptionsEnv = "VNCOPTIONS"

// sessionEnvironment turns the cluster's session policy into Xvnc arguments.
func sessionEnvironment(policy kasmv1alpha1.SessionPolicy) []corev1.EnvVar {
	options := sessionVNCOptions(policy)
	if options == "" {
		return nil
	}
	return []corev1.EnvVar{{Name: vncOptionsEnv, Value: options}}
}

// sessionVNCOptions renders the Xvnc arguments for a session policy.
//
// Exclusivity is deliberately NOT expressed here as -NeverShared=1, even though
// policy.Exclusive is set. Measured against KasmVNC 1.19 in production:
//
//   - Xvnc leaks its client slot. Workspaces were observed refusing every new
//     connection with "The server is already in use" while holding no TCP
//     connection at all, after the previous viewer had disconnected cleanly.
//   - -NeverShared=1 turns that leak into a permanent lockout, because it
//     refuses newcomers rather than displacing the incumbent, and it has no
//     timeout. The only recovery is restarting the pod.
//
// Exclusivity is enforced in the portal proxy instead, where a seat is held by
// a lease that expires on its own. The failure mode there is a bounded wait
// rather than an outage. Leaving Xvnc shared is what makes that safe: a leaked
// slot no longer blocks anybody.
//
// See docs/portal-and-gpu-sharing.md.
func sessionVNCOptions(policy kasmv1alpha1.SessionPolicy) string {
	var options []string
	if policy.IdleTimeout != nil && policy.IdleTimeout.Duration > 0 {
		options = append(
			options,
			fmt.Sprintf("-IdleTimeout=%d", int(policy.IdleTimeout.Duration.Seconds())),
		)
	}
	return strings.Join(options, " ")
}
