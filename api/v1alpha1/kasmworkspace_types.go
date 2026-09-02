/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type DesiredState string

const (
	DesiredStateRunning DesiredState = "Running"
	DesiredStateStopped DesiredState = "Stopped"
)

type AccessType string

const (
	AccessTypePortal       AccessType = "Portal"
	AccessTypeNodePort     AccessType = "NodePort"
	AccessTypeLoadBalancer AccessType = "LoadBalancer"
	AccessTypeIngress      AccessType = "Ingress"
)

type HealthMode string

const (
	HealthModeStandard   HealthMode = "Standard"
	HealthModeCompatible HealthMode = "Compatible"
	// HealthModeHTTP asks the desktop for an HTTP response rather than just a
	// TCP connection.
	//
	// It exists because KasmVNC can deadlock inside its own socket plumbing: the
	// X server main loop parks, stops accepting, and every new viewer hangs
	// forever on a connection that was established but will never be answered.
	// A TCP probe passes throughout — the kernel completes the handshake without
	// the process — so the pod stays Ready and nothing restarts it. Only asking
	// for an actual response tells the two states apart.
	//
	// Requires curl in the image, which is why it is opt-in rather than the
	// default.
	HealthModeHTTP HealthMode = "HTTP"
)

type WorkspacePhase string

const (
	WorkspacePhasePending  WorkspacePhase = "Pending"
	WorkspacePhaseCreating WorkspacePhase = "Creating"
	WorkspacePhaseRunning  WorkspacePhase = "Running"
	WorkspacePhaseStopped  WorkspacePhase = "Stopped"
	WorkspacePhaseDegraded WorkspacePhase = "Degraded"
	WorkspacePhaseFailed   WorkspacePhase = "Failed"
	WorkspacePhaseDeleting WorkspacePhase = "Deleting"
)

type ImageSpec struct {
	Repository string            `json:"repository"`
	PullPolicy corev1.PullPolicy `json:"pullPolicy,omitempty"`
}

// GPUMode selects how a workspace consumes GPU capacity.
//
// Exclusive requests whole devices through a standard device plugin resource
// such as nvidia.com/gpu. Shared requests a slice of a device through a
// GPU-sharing scheduler such as VKE mGPU, which exposes separate compute and
// memory resources.
type GPUMode string

const (
	GPUModeNone      GPUMode = "None"
	GPUModeExclusive GPUMode = "Exclusive"
	GPUModeShared    GPUMode = "Shared"
)

type GPUResources struct {
	// +kubebuilder:validation:Enum=None;Exclusive;Shared
	Mode GPUMode `json:"mode,omitempty"`

	// Count is the number of whole devices requested in Exclusive mode.
	Count int32 `json:"count,omitempty"`

	// ResourceName is the device plugin resource used in Exclusive mode.
	ResourceName string `json:"resourceName,omitempty"`

	// Cores is the percentage of a device's compute capacity requested in
	// Shared mode. Left at zero the cluster default applies.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	Cores int32 `json:"cores,omitempty"`

	// MemoryMiB is the device memory requested in Shared mode. Left at zero
	// the cluster default applies.
	// +kubebuilder:validation:Minimum=0
	MemoryMiB int32 `json:"memoryMiB,omitempty"`
}

type WorkspaceResources struct {
	CPURequest    resource.Quantity `json:"cpuRequest,omitempty,omitzero"`
	CPULimit      resource.Quantity `json:"cpuLimit,omitempty,omitzero"`
	MemoryRequest resource.Quantity `json:"memoryRequest,omitempty,omitzero"`
	MemoryLimit   resource.Quantity `json:"memoryLimit,omitempty,omitzero"`
	GPU           GPUResources      `json:"gpu,omitempty"`
}

type WorkspaceStorage struct {
	Enabled           bool              `json:"enabled,omitempty"`
	ExistingClaimName string            `json:"existingClaimName,omitempty"`
	StorageClassName  string            `json:"storageClassName,omitempty"`
	Size              resource.Quantity `json:"size,omitempty,omitzero"`
	MountDataPath     bool              `json:"mountDataPath,omitempty"`
}

type WorkspaceAccess struct {
	Type             AccessType `json:"type,omitempty"`
	Port             int32      `json:"port,omitempty"`
	NodePort         int32      `json:"nodePort,omitempty"`
	Hostname         string     `json:"hostname,omitempty"`
	IngressClassName string     `json:"ingressClassName,omitempty"`
	TLSSecretName    string     `json:"tlsSecretName,omitempty"`
}

type WorkspaceScheduling struct {
	NodeSelector     map[string]string   `json:"nodeSelector,omitempty"`
	Tolerations      []corev1.Toleration `json:"tolerations,omitempty"`
	Affinity         *corev1.Affinity    `json:"affinity,omitempty"`
	RuntimeClassName string              `json:"runtimeClassName,omitempty"`
}

type WorkspacePodOptions struct {
	ShmSize                       resource.Quantity             `json:"shmSize,omitempty"`
	HomeMountPath                 string                        `json:"homeMountPath,omitempty"`
	TerminationGracePeriodSeconds *int64                        `json:"terminationGracePeriodSeconds,omitempty"`
	ImagePullSecrets              []corev1.LocalObjectReference `json:"imagePullSecrets,omitempty"`
}

// BrowserPolicy restricts where the desktop's browser may go.
//
// Enforced by Chromium's own administrator policy rather than by the network,
// because the rules people actually want are about domains and Kubernetes
// NetworkPolicy only understands addresses. The browser shows its own "blocked
// by your administrator" page, so a refusal is legible instead of looking like
// the site is down.
type BrowserPolicy struct {
	// AllowedURLs are permitted even when a blocklist entry would otherwise
	// cover them, which is what makes "block everything, allow these" work.
	AllowedURLs []string `json:"allowedURLs,omitempty"`
	// BlockedURLs are refused. "*" blocks everything not on the allowlist.
	BlockedURLs []string `json:"blockedURLs,omitempty"`
}

type WorkspaceAdoption struct {
	Mode                 string `json:"mode,omitempty"`
	SourceDeploymentName string `json:"sourceDeploymentName,omitempty"`
	SourceServiceName    string `json:"sourceServiceName,omitempty"`
	SourceIngressName    string `json:"sourceIngressName,omitempty"`
	SourceSecretName     string `json:"sourceSecretName,omitempty"`
}

// KasmWorkspaceSpec defines the desired state of KasmWorkspace
type KasmWorkspaceSpec struct {
	DisplayName  string             `json:"displayName,omitempty"`
	Image        ImageSpec          `json:"image"`
	TemplateRef  string             `json:"templateRef,omitempty"`
	DesiredState DesiredState       `json:"desiredState,omitempty"`
	Resources    WorkspaceResources `json:"resources,omitempty,omitzero"`
	Storage      WorkspaceStorage   `json:"storage,omitempty,omitzero"`
	Access       WorkspaceAccess    `json:"access,omitempty"`
	HealthMode   HealthMode         `json:"healthMode,omitempty"`
	// BrowserPolicy limits which sites this desktop's browser can open. Nil
	// leaves the browser unrestricted.
	BrowserPolicy *BrowserPolicy      `json:"browserPolicy,omitempty"`
	Env           []corev1.EnvVar     `json:"env,omitempty"`
	Scheduling    WorkspaceScheduling `json:"scheduling,omitempty"`
	PodOptions    WorkspacePodOptions `json:"podOptions,omitempty"`
	Adoption      *WorkspaceAdoption  `json:"adoption,omitempty"`
}

// KasmWorkspaceStatus defines the observed state of KasmWorkspace.
type KasmWorkspaceStatus struct {
	// +listType=map
	// +listMapKey=type
	Conditions         []metav1.Condition `json:"conditions,omitempty"`
	Phase              WorkspacePhase     `json:"phase,omitempty"`
	URL                string             `json:"url,omitempty"`
	NodePort           int32              `json:"nodePort,omitempty"`
	PodName            string             `json:"podName,omitempty"`
	NodeName           string             `json:"nodeName,omitempty"`
	RestartCount       int32              `json:"restartCount,omitempty"`
	ObservedGeneration int64              `json:"observedGeneration,omitempty"`
	LastError          string             `json:"lastError,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="URL",type=string,JSONPath=".status.url"

// KasmWorkspace is the Schema for the kasmworkspaces API
type KasmWorkspace struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of KasmWorkspace
	// +required
	Spec KasmWorkspaceSpec `json:"spec"`

	// status defines the observed state of KasmWorkspace
	// +optional
	Status KasmWorkspaceStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// KasmWorkspaceList contains a list of KasmWorkspace
type KasmWorkspaceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []KasmWorkspace `json:"items"`
}

func init() {
	SchemeBuilder.Register(&KasmWorkspace{}, &KasmWorkspaceList{})
}
