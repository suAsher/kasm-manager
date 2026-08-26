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
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type WorkspaceLimits struct {
	MinCPU    resource.Quantity `json:"minCPU,omitempty"`
	MaxCPU    resource.Quantity `json:"maxCPU,omitempty"`
	MinMemory resource.Quantity `json:"minMemory,omitempty"`
	MaxMemory resource.Quantity `json:"maxMemory,omitempty"`
	MinDisk   resource.Quantity `json:"minDisk,omitempty"`
	MaxDisk   resource.Quantity `json:"maxDisk,omitempty"`
	MaxGPU    int32             `json:"maxGPU,omitempty"`
}

// PortalConfig describes the single external entry point that fronts every
// workspace, so operators do not have to publish one NodePort per session.
type PortalConfig struct {
	// BaseURL is the externally reachable origin of the manager, for example
	// https://118.196.147.103. Workspace URLs are derived from it.
	BaseURL string `json:"baseURL,omitempty"`

	// AccessLinkTTL bounds how long a signed workspace access link stays
	// valid. Left empty a built-in default applies.
	AccessLinkTTL *metav1.Duration `json:"accessLinkTTL,omitempty"`

	// OperatorLinkTTL bounds how long a management link stays valid.
	//
	// Separate from AccessLinkTTL because the two carry different power: a
	// desktop link opens one desktop, while a management link can restart
	// anybody's session in the namespace. Left empty a built-in default
	// applies, and a link may be issued for less but never for more.
	OperatorLinkTTL *metav1.Duration `json:"operatorLinkTTL,omitempty"`
}

// SessionPolicy controls how a workspace's VNC server treats concurrent
// viewers.
type SessionPolicy struct {
	// Exclusive refuses a second viewer instead of letting several people
	// share one screen and one mouse. It is what makes a forwarded access link
	// fail closed rather than silently turning into shared control.
	//
	// Note the failure mode it introduces: a client that vanishes without
	// closing its connection holds the desktop until that connection is
	// reaped, and until then the real user is refused. The portal keeps TCP
	// keepalive aggressive on inbound connections for exactly this reason.
	Exclusive bool `json:"exclusive,omitempty"`

	// IdleTimeout disconnects a viewer after this long without keyboard or
	// mouse input. Off by default: it also disconnects people who are only
	// watching, which is a worse trade than the stale connections it clears.
	IdleTimeout *metav1.Duration `json:"idleTimeout,omitempty"`
}

// SharedGPUConfig describes how a slice of a GPU is requested when a workspace
// uses GPUModeShared. The resource names are configurable because they are
// specific to the GPU-sharing scheduler in use; on VKE they are provided by the
// mGPU addon.
type SharedGPUConfig struct {
	Enabled bool `json:"enabled,omitempty"`

	// CoreResourceName carries the compute slice, expressed as a percentage of
	// one device, for example vke.volcengine.com/mgpu-core.
	CoreResourceName string `json:"coreResourceName,omitempty"`

	// MemoryResourceName carries the device memory slice in MiB, for example
	// vke.volcengine.com/mgpu-memory.
	MemoryResourceName string `json:"memoryResourceName,omitempty"`

	DefaultCores     int32 `json:"defaultCores,omitempty"`
	DefaultMemoryMiB int32 `json:"defaultMemoryMiB,omitempty"`

	// NodeSelector pins GPU workspaces to the nodes running the sharing agent.
	NodeSelector map[string]string `json:"nodeSelector,omitempty"`

	// DriverCapabilities is passed through as NVIDIA_DRIVER_CAPABILITIES. It
	// must include "graphics" for hardware accelerated OpenGL/WebGL.
	DriverCapabilities string `json:"driverCapabilities,omitempty"`

	// VisibleDevices is passed through as NVIDIA_VISIBLE_DEVICES in Shared
	// mode only. The mGPU agent leaves the variable empty, and an empty value
	// makes the container runtime skip mounting the DRM render nodes, so
	// hardware rendering silently degrades to software without it. Setting it
	// does not widen the slice: mGPU still caps device memory.
	//
	// It is deliberately not applied in Exclusive mode, where the device
	// plugin pins the variable to the assigned device and overriding it would
	// expose every GPU on the node.
	VisibleDevices string `json:"visibleDevices,omitempty"`

	// EGLCard and RenderDevice enable the image's VirtualGL path. Both must be
	// set and writable inside the container for hardware 3D to engage; the
	// image tests them with -w and falls back to software rendering otherwise.
	EGLCard      string `json:"eglCard,omitempty"`
	RenderDevice string `json:"renderDevice,omitempty"`
}

// KasmClusterConfigSpec defines the desired state of KasmClusterConfig
type KasmClusterConfigSpec struct {
	DefaultStorageClass    string             `json:"defaultStorageClass,omitempty"`
	DefaultDiskSize        resource.Quantity  `json:"defaultDiskSize,omitempty"`
	DefaultResources       WorkspaceResources `json:"defaultResources,omitempty"`
	DefaultShmSize         resource.Quantity  `json:"defaultShmSize,omitempty"`
	IngressClassName       string             `json:"ingressClassName,omitempty"`
	DomainSuffix           string             `json:"domainSuffix,omitempty"`
	TLSSecretName          string             `json:"tlsSecretName,omitempty"`
	ExternalNodeAddress    string             `json:"externalNodeAddress,omitempty"`
	NodePortMin            int32              `json:"nodePortMin,omitempty"`
	NodePortMax            int32              `json:"nodePortMax,omitempty"`
	GPUResourceName        string             `json:"gpuResourceName,omitempty"`
	GPURuntimeClassName    string             `json:"gpuRuntimeClassName,omitempty"`
	Portal                 PortalConfig       `json:"portal,omitempty"`
	Session                SessionPolicy      `json:"session,omitempty"`
	SharedGPU              SharedGPUConfig    `json:"sharedGPU,omitempty"`
	Limits                 WorkspaceLimits    `json:"limits,omitempty"`
	DiscoveryImagePrefixes []string           `json:"discoveryImagePrefixes,omitempty"`
	ManagedLabels          map[string]string  `json:"managedLabels,omitempty"`
}

// KasmClusterConfigStatus defines the observed state of KasmClusterConfig.
type KasmClusterConfigStatus struct {
	// +listType=map
	// +listMapKey=type
	Conditions         []metav1.Condition `json:"conditions,omitempty"`
	ObservedGeneration int64              `json:"observedGeneration,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster

// KasmClusterConfig is the Schema for the kasmclusterconfigs API
type KasmClusterConfig struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of KasmClusterConfig
	// +required
	Spec KasmClusterConfigSpec `json:"spec"`

	// status defines the observed state of KasmClusterConfig
	// +optional
	Status KasmClusterConfigStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// KasmClusterConfigList contains a list of KasmClusterConfig
type KasmClusterConfigList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []KasmClusterConfig `json:"items"`
}

func init() {
	SchemeBuilder.Register(&KasmClusterConfig{}, &KasmClusterConfigList{})
}
