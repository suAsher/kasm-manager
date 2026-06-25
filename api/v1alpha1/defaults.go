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
	if workspace.Spec.Storage.StorageClassName == "" {
		workspace.Spec.Storage.StorageClassName = "ebs-ssd"
	}
	if workspace.Spec.Storage.Size.IsZero() {
		workspace.Spec.Storage.Size = resource.MustParse("20Gi")
	}
	if workspace.Spec.Access.Type == "" {
		workspace.Spec.Access.Type = AccessTypeNodePort
	}
	if workspace.Spec.Access.Port == 0 {
		workspace.Spec.Access.Port = 6901
	}
	if workspace.Spec.HealthMode == "" {
		workspace.Spec.HealthMode = HealthModeCompatible
	}
	if workspace.Spec.Resources.CPURequest.IsZero() {
		workspace.Spec.Resources.CPURequest = resource.MustParse("500m")
	}
	if workspace.Spec.Resources.CPULimit.IsZero() {
		workspace.Spec.Resources.CPULimit = resource.MustParse("2")
	}
	if workspace.Spec.Resources.MemoryRequest.IsZero() {
		workspace.Spec.Resources.MemoryRequest = resource.MustParse("1Gi")
	}
	if workspace.Spec.Resources.MemoryLimit.IsZero() {
		workspace.Spec.Resources.MemoryLimit = resource.MustParse("4Gi")
	}
	if workspace.Spec.Resources.GPU.ResourceName == "" {
		workspace.Spec.Resources.GPU.ResourceName = "nvidia.com/gpu"
	}
	if workspace.Spec.PodOptions.HomeMountPath == "" {
		workspace.Spec.PodOptions.HomeMountPath = "/home/kasm-user"
	}
	if workspace.Spec.PodOptions.ShmSize.IsZero() {
		workspace.Spec.PodOptions.ShmSize = resource.MustParse("1Gi")
	}
}
