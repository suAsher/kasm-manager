package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

func (workspace *KasmWorkspace) ApplyDefaults() {
	if workspace.Spec.DesiredState == "" {
		workspace.Spec.DesiredState = DesiredStateRunning
	}
	if workspace.Spec.Image.PullPolicy == "" {
		workspace.Spec.Image.PullPolicy = corev1.PullIfNotPresent
	}
	if workspace.Spec.Storage.Enabled && workspace.Spec.Storage.ExistingClaimName == "" {
		if workspace.Spec.Storage.StorageClassName == "" {
			workspace.Spec.Storage.StorageClassName = "ebs-ssd"
		}
		if workspace.Spec.Storage.Size.IsZero() {
			workspace.Spec.Storage.Size = resource.MustParse("20Gi")
		}
	}
	if workspace.Spec.Access.Type == "" {
		workspace.Spec.Access.Type = AccessTypePortal
	}
	if workspace.Spec.Access.Port == 0 {
		workspace.Spec.Access.Port = 6901
	}
	if workspace.Spec.HealthMode == "" {
		workspace.Spec.HealthMode = HealthModeCompatible
	}
	applyGPUDefaults(&workspace.Spec.Resources.GPU)
	if workspace.Spec.PodOptions.HomeMountPath == "" {
		workspace.Spec.PodOptions.HomeMountPath = "/home/kasm-user"
	}
	if workspace.Spec.PodOptions.ShmSize.IsZero() {
		workspace.Spec.PodOptions.ShmSize = resource.MustParse("1Gi")
	}
}

// EffectiveGPUMode resolves the GPU mode of a workspace that may predate the
// mode field: those only ever carried a device count and a resource name. It
// lets callers reason about GPU intent without requiring ApplyDefaults to have
// run first.
func EffectiveGPUMode(gpu GPUResources) GPUMode {
	if gpu.Mode != "" {
		return gpu.Mode
	}
	if gpu.Count > 0 {
		return GPUModeExclusive
	}
	return GPUModeNone
}

func applyGPUDefaults(gpu *GPUResources) {
	gpu.Mode = EffectiveGPUMode(*gpu)
	if gpu.Mode != GPUModeExclusive {
		return
	}
	if gpu.Count == 0 {
		gpu.Count = 1
	}
	if gpu.ResourceName == "" {
		gpu.ResourceName = "nvidia.com/gpu"
	}
}
