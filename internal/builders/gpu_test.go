package builders

import (
	"testing"

	corev1 "k8s.io/api/core/v1"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

func fixtureSharedGPUConfig() kasmv1alpha1.SharedGPUConfig {
	return kasmv1alpha1.SharedGPUConfig{
		Enabled:            true,
		CoreResourceName:   "vke.volcengine.com/mgpu-core",
		MemoryResourceName: "vke.volcengine.com/mgpu-memory",
		DefaultCores:       3,
		DefaultMemoryMiB:   700,
		NodeSelector:       map[string]string{"vke.node.gpu.schedule": "mgpu"},
		DriverCapabilities: "all",
		VisibleDevices:     "all",
		EGLCard:            "/dev/dri/card1",
		RenderDevice:       "/dev/dri/renderD128",
	}
}

func TestBuildDeploymentRequestsSharedGPUSliceInsteadOfWholeDevice(t *testing.T) {
	// Arrange
	workspace := fixtureWorkspace()
	workspace.Spec.Resources.GPU = kasmv1alpha1.GPUResources{
		Mode:      kasmv1alpha1.GPUModeShared,
		Cores:     5,
		MemoryMiB: 2048,
	}

	// Act
	deployment := BuildDeploymentWithOptions(
		workspace,
		"browser-1-credentials",
		"browser-1-data",
		DeploymentOptions{SharedGPU: fixtureSharedGPUConfig()},
	)
	container := deployment.Spec.Template.Spec.Containers[0]

	// Assert
	for _, expected := range []struct {
		name  string
		value int64
	}{
		{name: "vke.volcengine.com/mgpu-core", value: 5},
		{name: "vke.volcengine.com/mgpu-memory", value: 2048},
	} {
		request := container.Resources.Requests[corev1.ResourceName(expected.name)]
		limit := container.Resources.Limits[corev1.ResourceName(expected.name)]
		if request.Value() != expected.value || limit.Value() != expected.value {
			t.Fatalf(
				"%s request/limit = %d/%d, want %d",
				expected.name,
				request.Value(),
				limit.Value(),
				expected.value,
			)
		}
	}
	if _, exclusive := container.Resources.Limits[corev1.ResourceName("nvidia.com/gpu")]; exclusive {
		t.Fatalf("shared workspace must not request a whole device: %#v", container.Resources.Limits)
	}
}

func TestBuildDeploymentFallsBackToClusterSharedGPUDefaults(t *testing.T) {
	// Arrange
	workspace := fixtureWorkspace()
	workspace.Spec.Resources.GPU = kasmv1alpha1.GPUResources{Mode: kasmv1alpha1.GPUModeShared}

	// Act
	deployment := BuildDeploymentWithOptions(
		workspace,
		"browser-1-credentials",
		"",
		DeploymentOptions{SharedGPU: fixtureSharedGPUConfig()},
	)
	container := deployment.Spec.Template.Spec.Containers[0]

	// Assert
	cores := container.Resources.Requests[corev1.ResourceName("vke.volcengine.com/mgpu-core")]
	memory := container.Resources.Requests[corev1.ResourceName("vke.volcengine.com/mgpu-memory")]
	if cores.Value() != 3 || memory.Value() != 700 {
		t.Fatalf("cores/memory = %d/%d, want 3/700", cores.Value(), memory.Value())
	}
}

func TestBuildDeploymentEnablesHardwareRenderingForGPUWorkspaces(t *testing.T) {
	// Arrange
	workspace := fixtureWorkspace()
	workspace.Spec.Resources.GPU = kasmv1alpha1.GPUResources{Mode: kasmv1alpha1.GPUModeShared}

	// Act
	deployment := BuildDeploymentWithOptions(
		workspace,
		"browser-1-credentials",
		"",
		DeploymentOptions{SharedGPU: fixtureSharedGPUConfig()},
	)
	container := deployment.Spec.Template.Spec.Containers[0]

	// Assert
	expected := map[string]string{
		"NVIDIA_DRIVER_CAPABILITIES": "all",
		"NVIDIA_VISIBLE_DEVICES":     "all",
		"KASM_EGL_CARD":              "/dev/dri/card1",
		"KASM_RENDERD":               "/dev/dri/renderD128",
	}
	for name, value := range expected {
		if got := environmentValue(container.Env, name); got != value {
			t.Fatalf("%s = %q, want %q", name, got, value)
		}
	}
	selector := deployment.Spec.Template.Spec.NodeSelector
	if selector["vke.node.gpu.schedule"] != "mgpu" {
		t.Fatalf("node selector = %#v", selector)
	}
}

func TestBuildDeploymentLeavesNonGPUWorkspacesUntouched(t *testing.T) {
	// Arrange
	workspace := fixtureWorkspace()
	workspace.Spec.Resources.GPU = kasmv1alpha1.GPUResources{Mode: kasmv1alpha1.GPUModeNone}
	workspace.Spec.Scheduling.NodeSelector = map[string]string{"pool": "cpu"}

	// Act
	deployment := BuildDeploymentWithOptions(
		workspace,
		"browser-1-credentials",
		"",
		DeploymentOptions{SharedGPU: fixtureSharedGPUConfig()},
	)
	container := deployment.Spec.Template.Spec.Containers[0]

	// Assert
	if environmentValue(container.Env, "KASM_EGL_CARD") != "" {
		t.Fatalf("non-GPU workspace must not carry rendering env: %#v", container.Env)
	}
	selector := deployment.Spec.Template.Spec.NodeSelector
	if len(selector) != 1 || selector["pool"] != "cpu" {
		t.Fatalf("node selector = %#v, want only the workspace selector", selector)
	}
	for name := range container.Resources.Limits {
		if name != corev1.ResourceCPU && name != corev1.ResourceMemory {
			t.Fatalf("unexpected resource %q on a non-GPU workspace", name)
		}
	}
}

func TestBuildDeploymentLetsWorkspaceEnvironmentOverridePlatformDefaults(t *testing.T) {
	// Arrange
	workspace := fixtureWorkspace()
	workspace.Spec.Resources.GPU = kasmv1alpha1.GPUResources{Mode: kasmv1alpha1.GPUModeShared}
	workspace.Spec.Env = []corev1.EnvVar{{Name: "KASM_EGL_CARD", Value: "/dev/dri/card2"}}

	// Act
	deployment := BuildDeploymentWithOptions(
		workspace,
		"browser-1-credentials",
		"",
		DeploymentOptions{SharedGPU: fixtureSharedGPUConfig()},
	)
	container := deployment.Spec.Template.Spec.Containers[0]

	// Assert
	if got := environmentValue(container.Env, "KASM_EGL_CARD"); got != "/dev/dri/card2" {
		t.Fatalf("KASM_EGL_CARD = %q, want the workspace override", got)
	}
	occurrences := 0
	for _, variable := range container.Env {
		if variable.Name == "KASM_EGL_CARD" {
			occurrences++
		}
	}
	if occurrences != 1 {
		t.Fatalf("KASM_EGL_CARD appears %d times, want 1", occurrences)
	}
}

func TestBuildServiceKeepsPortalWorkspacesOffNodePorts(t *testing.T) {
	// Arrange
	workspace := fixtureWorkspace()
	workspace.Spec.Access.Type = kasmv1alpha1.AccessTypePortal

	// Act
	service := BuildService(workspace)

	// Assert
	if service.Spec.Type != corev1.ServiceTypeClusterIP {
		t.Fatalf("service type = %s, want ClusterIP", service.Spec.Type)
	}
	if service.Spec.Ports[0].NodePort != 0 {
		t.Fatalf("node port = %d, want 0", service.Spec.Ports[0].NodePort)
	}
}

func environmentValue(environment []corev1.EnvVar, name string) string {
	for _, variable := range environment {
		if variable.Name == name {
			return variable.Value
		}
	}
	return ""
}

// Exclusive mode must leave NVIDIA_VISIBLE_DEVICES to the device plugin, which
// pins it to the assigned device; overriding it would expose every GPU on the
// node. Shared mode is the opposite case: the mGPU agent leaves it empty and
// the render nodes are only mounted when it is set.
func TestBuildDeploymentOnlyOverridesVisibleDevicesForSharedGPU(t *testing.T) {
	tests := []struct {
		name string
		gpu  kasmv1alpha1.GPUResources
		want string
	}{
		{
			name: "shared",
			gpu:  kasmv1alpha1.GPUResources{Mode: kasmv1alpha1.GPUModeShared},
			want: "all",
		},
		{
			name: "exclusive",
			gpu: kasmv1alpha1.GPUResources{
				Mode:         kasmv1alpha1.GPUModeExclusive,
				Count:        1,
				ResourceName: "nvidia.com/gpu",
			},
			want: "",
		},
		{
			name: "none",
			gpu:  kasmv1alpha1.GPUResources{Mode: kasmv1alpha1.GPUModeNone},
			want: "",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Arrange
			workspace := fixtureWorkspace()
			workspace.Spec.Resources.GPU = test.gpu

			// Act
			deployment := BuildDeploymentWithOptions(
				workspace,
				"browser-1-credentials",
				"",
				DeploymentOptions{SharedGPU: fixtureSharedGPUConfig()},
			)
			container := deployment.Spec.Template.Spec.Containers[0]

			// Assert
			if got := environmentValue(container.Env, "NVIDIA_VISIBLE_DEVICES"); got != test.want {
				t.Fatalf("NVIDIA_VISIBLE_DEVICES = %q, want %q", got, test.want)
			}
		})
	}
}
