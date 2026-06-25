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
