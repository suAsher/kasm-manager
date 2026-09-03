package builders

import (
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

func TestBuildDeploymentPersistsHomeAndRequestsGPU(t *testing.T) {
	workspace := fixtureWorkspace()
	workspace.Spec.Resources.GPU.Count = 1

	deployment := BuildDeployment(workspace, "browser-1-credentials", "browser-1-data")
	container := deployment.Spec.Template.Spec.Containers[0]

	if deployment.Spec.Strategy.Type != appsv1.RecreateDeploymentStrategyType {
		t.Fatalf("strategy = %s", deployment.Spec.Strategy.Type)
	}
	gpuLimit := container.Resources.Limits[corev1.ResourceName("nvidia.com/gpu")]
	if gpuLimit.Value() != 1 {
		t.Fatalf("GPU limit missing: %#v", container.Resources.Limits)
	}
	gpuRequest := container.Resources.Requests[corev1.ResourceName("nvidia.com/gpu")]
	if gpuRequest.Value() != 1 {
		t.Fatalf("GPU request missing: %#v", container.Resources.Requests)
	}
	assertMount(t, container.VolumeMounts, "data", "/home/kasm-user")
	assertMount(t, container.VolumeMounts, "shm", "/dev/shm")
	if container.EnvFrom[0].SecretRef.Name != "browser-1-credentials" {
		t.Fatalf("secret ref = %#v", container.EnvFrom)
	}
	if deployment.Spec.Template.Spec.SecurityContext.RunAsUser == nil ||
		*deployment.Spec.Template.Spec.SecurityContext.RunAsUser != 1000 {
		t.Fatalf("pod security context = %#v", deployment.Spec.Template.Spec.SecurityContext)
	}
	if len(deployment.Spec.Template.Spec.InitContainers) != 1 ||
		!strings.Contains(deployment.Spec.Template.Spec.InitContainers[0].Image, "@sha256:") {
		t.Fatalf("init container is not pinned: %#v", deployment.Spec.Template.Spec.InitContainers)
	}
	assertControlledByWorkspace(t, deployment.OwnerReferences, workspace)
}

func TestBuildDeploymentUsesCustomPermissionInitImage(t *testing.T) {
	workspace := fixtureWorkspace()
	image := "harbor.example.com/library/busybox@sha256:abc123"

	deployment := BuildDeploymentWithOptions(
		workspace,
		"browser-1-credentials",
		"browser-1-data",
		DeploymentOptions{PermissionImage: image},
	)

	if deployment.Spec.Template.Spec.InitContainers[0].Image != image {
		t.Fatalf("permission init image = %q", deployment.Spec.Template.Spec.InitContainers[0].Image)
	}
}

func TestBuildDeploymentOmitsEmptyCPUAndMemoryResources(t *testing.T) {
	workspace := fixtureWorkspace()
	workspace.Spec.Resources.CPURequest = resource.Quantity{}
	workspace.Spec.Resources.CPULimit = resource.Quantity{}
	workspace.Spec.Resources.MemoryRequest = resource.Quantity{}
	workspace.Spec.Resources.MemoryLimit = resource.Quantity{}

	deployment := BuildDeployment(workspace, "browser-1-credentials", "")
	container := deployment.Spec.Template.Spec.Containers[0]

	if _, ok := container.Resources.Requests[corev1.ResourceCPU]; ok {
		t.Fatalf("CPU request should be omitted: %#v", container.Resources.Requests)
	}
	if _, ok := container.Resources.Requests[corev1.ResourceMemory]; ok {
		t.Fatalf("memory request should be omitted: %#v", container.Resources.Requests)
	}
	if _, ok := container.Resources.Limits[corev1.ResourceCPU]; ok {
		t.Fatalf("CPU limit should be omitted: %#v", container.Resources.Limits)
	}
	if _, ok := container.Resources.Limits[corev1.ResourceMemory]; ok {
		t.Fatalf("memory limit should be omitted: %#v", container.Resources.Limits)
	}
}

func TestBuildDeploymentUsesHealthModeSpecificProbes(t *testing.T) {
	workspace := fixtureWorkspace()
	workspace.Spec.HealthMode = kasmv1alpha1.HealthModeStandard

	standard := BuildDeployment(workspace, "credentials", "data").Spec.Template.Spec.Containers[0]
	if standard.StartupProbe.Exec == nil ||
		standard.ReadinessProbe.Exec == nil ||
		standard.LivenessProbe.Exec == nil {
		t.Fatalf("standard probes = %#v %#v %#v", standard.StartupProbe, standard.ReadinessProbe, standard.LivenessProbe)
	}

	workspace.Spec.HealthMode = kasmv1alpha1.HealthModeCompatible
	compatible := BuildDeployment(workspace, "credentials", "data").Spec.Template.Spec.Containers[0]
	if compatible.StartupProbe.TCPSocket == nil ||
		compatible.ReadinessProbe.TCPSocket == nil ||
		compatible.LivenessProbe.TCPSocket == nil {
		t.Fatalf(
			"compatible probes = %#v %#v %#v",
			compatible.StartupProbe,
			compatible.ReadinessProbe,
			compatible.LivenessProbe,
		)
	}
}

func TestHTTPHealthModeAsksForAnAnswerNotJustAConnection(t *testing.T) {
	// Arrange: a deadlocked KasmVNC still completes the TCP handshake — the
	// kernel does that without the process — so a TCP probe passes while every
	// viewer hangs forever. Only a real request tells the two apart.
	workspace := fixtureWorkspace()
	workspace.Spec.HealthMode = kasmv1alpha1.HealthModeHTTP

	// Act
	container := BuildDeployment(workspace, "credentials", "data").Spec.Template.Spec.Containers[0]

	// Assert
	for name, probe := range map[string]*corev1.Probe{
		"startup":   container.StartupProbe,
		"readiness": container.ReadinessProbe,
		"liveness":  container.LivenessProbe,
	} {
		if probe.Exec == nil {
			t.Fatalf("%s probe = %#v, want an exec probe", name, probe)
		}
		if probe.TCPSocket != nil {
			t.Fatalf("%s probe still accepts a bare connection as health", name)
		}
		command := strings.Join(probe.Exec.Command, " ")
		if !strings.Contains(command, "curl") || !strings.Contains(command, "https://127.0.0.1:") {
			t.Fatalf("%s probe command = %q", name, command)
		}
	}

	// Restarting discards whatever the person had open, so liveness must be
	// slower to act than readiness: minutes of silence, not seconds.
	readinessBudget := container.ReadinessProbe.PeriodSeconds * container.ReadinessProbe.FailureThreshold
	livenessBudget := container.LivenessProbe.PeriodSeconds * container.LivenessProbe.FailureThreshold
	if livenessBudget <= readinessBudget {
		t.Fatalf(
			"liveness gives up after %ds and readiness after %ds; a busy desktop would be killed before it is merely marked unready",
			livenessBudget,
			readinessBudget,
		)
	}
}

func TestBuildDeploymentUsesZeroReplicasWhenStopped(t *testing.T) {
	workspace := fixtureWorkspace()
	workspace.Spec.DesiredState = kasmv1alpha1.DesiredStateStopped

	deployment := BuildDeployment(workspace, "credentials", "data")

	if deployment.Spec.Replicas == nil || *deployment.Spec.Replicas != 0 {
		t.Fatalf("replicas = %#v", deployment.Spec.Replicas)
	}
}

func TestBuildDeploymentDoesNotAliasWorkspaceMaps(t *testing.T) {
	workspace := fixtureWorkspace()
	workspace.Spec.Scheduling.NodeSelector = map[string]string{"node-type": "gpu"}

	deployment := BuildDeployment(workspace, "credentials", "data")
	deployment.Spec.Template.Spec.NodeSelector["node-type"] = "cpu"

	if workspace.Spec.Scheduling.NodeSelector["node-type"] != "gpu" {
		t.Fatalf("workspace node selector was mutated: %#v", workspace.Spec.Scheduling.NodeSelector)
	}
}

func TestBuildDeploymentPropagatesRestartAnnotationToPodTemplate(t *testing.T) {
	workspace := fixtureWorkspace()
	workspace.Annotations = map[string]string{
		"kasm.wellspiking.ai/restartedAt": "2026-06-25T12:00:00Z",
	}

	deployment := BuildDeployment(workspace, "credentials", "data")

	if deployment.Spec.Template.Annotations["kasm.wellspiking.ai/restartedAt"] !=
		"2026-06-25T12:00:00Z" {
		t.Fatalf("pod template annotations = %#v", deployment.Spec.Template.Annotations)
	}
}

func TestBuildSecretContainsOnlyVNCPW(t *testing.T) {
	workspace := fixtureWorkspace()

	secret := BuildSecret(workspace, "generated-password")

	if len(secret.StringData) != 1 || secret.StringData["VNC_PW"] != "generated-password" {
		t.Fatalf("secret data = %#v", secret.StringData)
	}
	assertControlledByWorkspace(t, secret.OwnerReferences, workspace)
}

func TestBuildPVCUsesEBSAndIsNotOwned(t *testing.T) {
	workspace := fixtureWorkspace()

	claim := BuildPVC(workspace)

	if claim == nil {
		t.Fatal("expected PVC")
	}
	if len(claim.OwnerReferences) != 0 {
		t.Fatalf("PVC must be retained independently: %#v", claim.OwnerReferences)
	}
	if claim.Spec.StorageClassName == nil || *claim.Spec.StorageClassName != "ebs-ssd" {
		t.Fatalf("storage class = %#v", claim.Spec.StorageClassName)
	}
	if len(claim.Spec.AccessModes) != 1 || claim.Spec.AccessModes[0] != corev1.ReadWriteOnce {
		t.Fatalf("access modes = %#v", claim.Spec.AccessModes)
	}
	if claim.Spec.Resources.Requests.Storage().Cmp(resource.MustParse("20Gi")) != 0 {
		t.Fatalf("storage = %s", claim.Spec.Resources.Requests.Storage().String())
	}
}

func TestBuildPVCReusesExistingClaim(t *testing.T) {
	workspace := fixtureWorkspace()
	workspace.Spec.Storage.ExistingClaimName = "retained-data"

	if claim := BuildPVC(workspace); claim != nil {
		t.Fatalf("expected no new PVC, got %#v", claim)
	}
	if got := DataClaimName(workspace); got != "retained-data" {
		t.Fatalf("claim name = %q", got)
	}
}

func TestBuildServiceSupportsAutomaticNodePort(t *testing.T) {
	workspace := fixtureWorkspace()
	workspace.Spec.Access.NodePort = 0

	service := BuildService(workspace)

	if service.Spec.Type != corev1.ServiceTypeNodePort {
		t.Fatalf("service type = %s", service.Spec.Type)
	}
	if service.Spec.Ports[0].NodePort != 0 {
		t.Fatalf("nodePort = %d", service.Spec.Ports[0].NodePort)
	}
	if service.Spec.Ports[0].Port != 6901 ||
		service.Spec.Ports[0].TargetPort.IntValue() != 6901 {
		t.Fatalf("ports = %#v", service.Spec.Ports)
	}
	assertControlledByWorkspace(t, service.OwnerReferences, workspace)
}

func TestBuildServiceSupportsLoadBalancer(t *testing.T) {
	workspace := fixtureWorkspace()
	workspace.Spec.Access.Type = kasmv1alpha1.AccessTypeLoadBalancer
	workspace.Spec.Access.NodePort = 0

	service := BuildService(workspace)

	if service.Spec.Type != corev1.ServiceTypeLoadBalancer {
		t.Fatalf("service type = %s", service.Spec.Type)
	}
	if service.Spec.Ports[0].NodePort != 0 {
		t.Fatalf("nodePort = %d", service.Spec.Ports[0].NodePort)
	}
	if service.Spec.Ports[0].Port != 6901 ||
		service.Spec.Ports[0].TargetPort.IntValue() != 6901 {
		t.Fatalf("ports = %#v", service.Spec.Ports)
	}
	assertControlledByWorkspace(t, service.OwnerReferences, workspace)
}

func TestBuildIngressUsesHTTPSAndTLS(t *testing.T) {
	workspace := fixtureWorkspace()
	workspace.Spec.Access = kasmv1alpha1.WorkspaceAccess{
		Type:             kasmv1alpha1.AccessTypeIngress,
		Port:             6901,
		Hostname:         "browser-1.example.com",
		IngressClassName: "nginx",
		TLSSecretName:    "workspace-tls",
	}

	ingress := BuildIngress(workspace, "browser-1")

	if ingress == nil {
		t.Fatal("expected Ingress")
	}
	if ingress.Annotations["nginx.ingress.kubernetes.io/backend-protocol"] != "HTTPS" {
		t.Fatalf("annotations = %#v", ingress.Annotations)
	}
	if ingress.Spec.IngressClassName == nil || *ingress.Spec.IngressClassName != "nginx" {
		t.Fatalf("IngressClass = %#v", ingress.Spec.IngressClassName)
	}
	if ingress.Spec.Rules[0].Host != "browser-1.example.com" {
		t.Fatalf("host = %q", ingress.Spec.Rules[0].Host)
	}
	if len(ingress.Spec.TLS) != 1 || ingress.Spec.TLS[0].SecretName != "workspace-tls" {
		t.Fatalf("TLS = %#v", ingress.Spec.TLS)
	}
	assertControlledByWorkspace(t, ingress.OwnerReferences, workspace)
}

func fixtureWorkspace() *kasmv1alpha1.KasmWorkspace {
	return &kasmv1alpha1.KasmWorkspace{
		TypeMeta: metav1.TypeMeta{
			APIVersion: kasmv1alpha1.GroupVersion.String(),
			Kind:       "KasmWorkspace",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      "browser-1",
			Namespace: "team-a",
			UID:       types.UID("workspace-uid"),
		},
		Spec: kasmv1alpha1.KasmWorkspaceSpec{
			Image: kasmv1alpha1.ImageSpec{
				Repository: "harbor.wellspiking.ai/hub/kasmweb/chromium@sha256:511af8e5f326e6eac84e7659a0bca831762d4f1a4effa3d60cd1d72ffe7a3af2",
				PullPolicy: corev1.PullIfNotPresent,
			},
			DesiredState: kasmv1alpha1.DesiredStateRunning,
			Resources: kasmv1alpha1.WorkspaceResources{
				CPURequest:    resource.MustParse("500m"),
				CPULimit:      resource.MustParse("2"),
				MemoryRequest: resource.MustParse("1Gi"),
				MemoryLimit:   resource.MustParse("4Gi"),
				GPU: kasmv1alpha1.GPUResources{
					ResourceName: "nvidia.com/gpu",
				},
			},
			Storage: kasmv1alpha1.WorkspaceStorage{
				Enabled:          true,
				StorageClassName: "ebs-ssd",
				Size:             resource.MustParse("20Gi"),
			},
			Access: kasmv1alpha1.WorkspaceAccess{
				Type: kasmv1alpha1.AccessTypeNodePort,
				Port: 6901,
			},
			HealthMode: kasmv1alpha1.HealthModeCompatible,
			PodOptions: kasmv1alpha1.WorkspacePodOptions{
				ShmSize:       resource.MustParse("1Gi"),
				HomeMountPath: "/home/kasm-user",
			},
		},
	}
}

func assertMount(t *testing.T, mounts []corev1.VolumeMount, name, path string) {
	t.Helper()
	for _, mount := range mounts {
		if mount.Name == name && mount.MountPath == path {
			return
		}
	}
	t.Fatalf("mount %s at %s not found in %#v", name, path, mounts)
}

func assertControlledByWorkspace(
	t *testing.T,
	references []metav1.OwnerReference,
	workspace *kasmv1alpha1.KasmWorkspace,
) {
	t.Helper()
	if len(references) != 1 ||
		references[0].UID != workspace.UID ||
		references[0].Kind != "KasmWorkspace" {
		t.Fatalf("owner references = %#v", references)
	}
}

func TestBrowserPolicyLandsBesideTheImagesOwnPolicies(t *testing.T) {
	// Arrange: the image ships its own policy files in that directory, one of
	// which blocks file://. Mounting the directory would hide them; only this
	// one file may appear.
	workspace := fixtureWorkspace()
	workspace.Spec.BrowserPolicy = &kasmv1alpha1.BrowserPolicy{
		BlockedURLs: []string{"*"},
		AllowedURLs: []string{"label.example.com"},
	}

	// Act
	deployment := BuildDeployment(workspace, "credentials", "data")
	policy := BuildBrowserPolicy(workspace)
	container := deployment.Spec.Template.Spec.Containers[0]

	// Assert
	if policy == nil {
		t.Fatal("no ConfigMap was built for a workspace with a policy")
	}
	document := policy.Data["policy.json"]
	for _, wanted := range []string{`"URLBlocklist":["*"]`, `"URLAllowlist":["label.example.com"]`} {
		if !strings.Contains(document, wanted) {
			t.Fatalf("policy = %s, want it to contain %s", document, wanted)
		}
	}

	var mount *corev1.VolumeMount
	for index := range container.VolumeMounts {
		if container.VolumeMounts[index].Name == "browser-policy" {
			mount = &container.VolumeMounts[index]
		}
	}
	if mount == nil {
		t.Fatalf("the policy is not mounted: %#v", container.VolumeMounts)
	}
	if mount.SubPath == "" {
		t.Fatal("mounted without subPath, which would hide the image's own policy files")
	}
	// The name has to sort after every policy file the image ships: Chromium
	// reads the directory alphabetically and the last file to mention a policy
	// wins. Landing before the image's "urlblocklist.json" silently discarded
	// our blocklist while leaving the file on disk looking correct.
	if mount.MountPath != "/etc/chromium/policies/managed/zz-kasm-manager.json" {
		t.Fatalf("mountPath = %q", mount.MountPath)
	}
	shipped := []string{"default_managed_policy.json", "urlblocklist.json"}
	ours := mount.MountPath[len("/etc/chromium/policies/managed/"):]
	for _, other := range shipped {
		if ours < other {
			t.Fatalf("%q sorts before %q, so the image's policy would override ours", ours, other)
		}
	}
	if !mount.ReadOnly {
		t.Fatal("the policy is writable from inside the desktop")
	}
}

func TestChangingTheBrowserPolicyRollsTheDesktop(t *testing.T) {
	// Arrange: Chromium reads policy once at start, and a subPath mount never
	// sees a ConfigMap update — so without a template change an edited allowlist
	// would apply to nobody already running.
	workspace := fixtureWorkspace()
	workspace.Spec.BrowserPolicy = &kasmv1alpha1.BrowserPolicy{AllowedURLs: []string{"a.example.com"}}
	before := BuildDeployment(workspace, "credentials", "data").
		Spec.Template.Annotations[BrowserPolicyChecksumAnnotation]

	// Act
	workspace.Spec.BrowserPolicy.AllowedURLs = []string{"b.example.com"}
	after := BuildDeployment(workspace, "credentials", "data").
		Spec.Template.Annotations[BrowserPolicyChecksumAnnotation]

	// Assert
	if before == "" || after == "" {
		t.Fatalf("checksum annotation missing: before=%q after=%q", before, after)
	}
	if before == after {
		t.Fatal("the pod template did not change, so running desktops would keep the old policy")
	}
}

func TestNoBrowserPolicyLeavesTheDesktopUnrestricted(t *testing.T) {
	// Arrange
	workspace := fixtureWorkspace()

	// Act
	deployment := BuildDeployment(workspace, "credentials", "data")

	// Assert
	if policy := BuildBrowserPolicy(workspace); policy != nil {
		t.Fatalf("built a policy for a workspace that has none: %#v", policy)
	}
	for _, mount := range deployment.Spec.Template.Spec.Containers[0].VolumeMounts {
		if mount.Name == "browser-policy" {
			t.Fatal("an unrestricted desktop still mounts a policy file")
		}
	}
	for _, volume := range deployment.Spec.Template.Spec.Volumes {
		if volume.Name == "browser-policy" {
			t.Fatal("an unrestricted desktop still carries the policy volume")
		}
	}
}
