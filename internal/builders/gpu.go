package builders

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

const (
	// DefaultSharedGPUCoreResource and DefaultSharedGPUMemoryResource are the
	// extended resources published by the VKE mGPU addon once a GPU node
	// carries the vke.node.gpu.schedule=mgpu label.
	DefaultSharedGPUCoreResource   = "vke.volcengine.com/mgpu-core"
	DefaultSharedGPUMemoryResource = "vke.volcengine.com/mgpu-memory"

	driverCapabilitiesEnv = "NVIDIA_DRIVER_CAPABILITIES"
	visibleDevicesEnv     = "NVIDIA_VISIBLE_DEVICES"
	eglCardEnv            = "KASM_EGL_CARD"
	renderDeviceEnv       = "KASM_RENDERD"
)

// gpuResources returns the resource entries a workspace must request for its
// GPU mode. Shared mode requests a compute slice and a memory slice instead of
// a whole device, which is what lets many sessions land on one card.
func gpuResources(
	gpu kasmv1alpha1.GPUResources,
	config kasmv1alpha1.SharedGPUConfig,
) corev1.ResourceList {
	switch kasmv1alpha1.EffectiveGPUMode(gpu) {
	case kasmv1alpha1.GPUModeExclusive:
		if gpu.Count <= 0 || gpu.ResourceName == "" {
			return nil
		}
		return corev1.ResourceList{
			corev1.ResourceName(gpu.ResourceName): *resource.NewQuantity(
				int64(gpu.Count),
				resource.DecimalSI,
			),
		}
	case kasmv1alpha1.GPUModeShared:
		cores := sharedGPUCores(gpu, config)
		memoryMiB := sharedGPUMemoryMiB(gpu, config)
		if cores <= 0 || memoryMiB <= 0 {
			return nil
		}
		return corev1.ResourceList{
			corev1.ResourceName(sharedCoreResourceName(config)): *resource.NewQuantity(
				int64(cores),
				resource.DecimalSI,
			),
			corev1.ResourceName(sharedMemoryResourceName(config)): *resource.NewQuantity(
				int64(memoryMiB),
				resource.DecimalSI,
			),
		}
	default:
		return nil
	}
}

// gpuEnvironment returns the variables the Kasm image needs to route rendering
// through the GPU. The image only engages VirtualGL when both the EGL card and
// the render device are set and writable inside the container, and the NVIDIA
// runtime only exposes those device nodes when the driver capabilities include
// "graphics".
func gpuEnvironment(
	gpu kasmv1alpha1.GPUResources,
	config kasmv1alpha1.SharedGPUConfig,
) []corev1.EnvVar {
	mode := kasmv1alpha1.EffectiveGPUMode(gpu)
	if mode == kasmv1alpha1.GPUModeNone {
		return nil
	}

	candidates := []struct {
		name  string
		value string
	}{
		{name: driverCapabilitiesEnv, value: config.DriverCapabilities},
		{name: eglCardEnv, value: config.EGLCard},
		{name: renderDeviceEnv, value: config.RenderDevice},
	}
	if mode == kasmv1alpha1.GPUModeShared {
		// Only in Shared mode: in Exclusive mode the device plugin owns this
		// variable and overriding it would expose every GPU on the node.
		candidates = append(candidates, struct {
			name  string
			value string
		}{name: visibleDevicesEnv, value: config.VisibleDevices})
	}

	var environment []corev1.EnvVar
	for _, variable := range candidates {
		if variable.value == "" {
			continue
		}
		environment = append(environment, corev1.EnvVar{
			Name:  variable.name,
			Value: variable.value,
		})
	}
	return environment
}

// gpuNodeSelector merges the workspace selector with the cluster's GPU node
// selector. The workspace keeps the last word so an operator can still pin a
// single session to a specific node.
func gpuNodeSelector(
	gpu kasmv1alpha1.GPUResources,
	config kasmv1alpha1.SharedGPUConfig,
	workspaceSelector map[string]string,
) map[string]string {
	if kasmv1alpha1.EffectiveGPUMode(gpu) == kasmv1alpha1.GPUModeNone ||
		len(config.NodeSelector) == 0 {
		return cloneStringMap(workspaceSelector)
	}

	merged := make(map[string]string, len(config.NodeSelector)+len(workspaceSelector))
	for key, value := range config.NodeSelector {
		merged[key] = value
	}
	for key, value := range workspaceSelector {
		merged[key] = value
	}
	return merged
}

func sharedGPUCores(
	gpu kasmv1alpha1.GPUResources,
	config kasmv1alpha1.SharedGPUConfig,
) int32 {
	if gpu.Cores > 0 {
		return gpu.Cores
	}
	return config.DefaultCores
}

func sharedGPUMemoryMiB(
	gpu kasmv1alpha1.GPUResources,
	config kasmv1alpha1.SharedGPUConfig,
) int32 {
	if gpu.MemoryMiB > 0 {
		return gpu.MemoryMiB
	}
	return config.DefaultMemoryMiB
}

func sharedCoreResourceName(config kasmv1alpha1.SharedGPUConfig) string {
	if config.CoreResourceName != "" {
		return config.CoreResourceName
	}
	return DefaultSharedGPUCoreResource
}

func sharedMemoryResourceName(config kasmv1alpha1.SharedGPUConfig) string {
	if config.MemoryResourceName != "" {
		return config.MemoryResourceName
	}
	return DefaultSharedGPUMemoryResource
}

// mergeEnvironment concatenates environment lists, letting later entries
// override earlier ones by name so explicit workspace settings win over the
// platform defaults.
func mergeEnvironment(lists ...[]corev1.EnvVar) []corev1.EnvVar {
	indexByName := map[string]int{}
	var merged []corev1.EnvVar
	for _, list := range lists {
		for _, variable := range list {
			if index, seen := indexByName[variable.Name]; seen {
				merged[index] = variable
				continue
			}
			indexByName[variable.Name] = len(merged)
			merged = append(merged, variable)
		}
	}
	return merged
}
