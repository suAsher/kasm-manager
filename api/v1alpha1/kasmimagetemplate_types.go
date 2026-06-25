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

type ProbeSettings struct {
	Scheme                  corev1.URIScheme `json:"scheme,omitempty"`
	Path                    string           `json:"path,omitempty"`
	InitialDelaySeconds     int32            `json:"initialDelaySeconds,omitempty"`
	PeriodSeconds           int32            `json:"periodSeconds,omitempty"`
	FailureThreshold        int32            `json:"failureThreshold,omitempty"`
	StartupFailureThreshold int32            `json:"startupFailureThreshold,omitempty"`
}

type TemplateOverrides struct {
	Image      bool `json:"image,omitempty"`
	Resources  bool `json:"resources,omitempty"`
	Storage    bool `json:"storage,omitempty"`
	Access     bool `json:"access,omitempty"`
	Env        bool `json:"env,omitempty"`
	Scheduling bool `json:"scheduling,omitempty"`
	Health     bool `json:"health,omitempty"`
}

// KasmImageTemplateSpec defines the desired state of KasmImageTemplate
type KasmImageTemplateSpec struct {
	Description        string                        `json:"description,omitempty"`
	Image              ImageSpec                     `json:"image"`
	DefaultResources   WorkspaceResources            `json:"defaultResources,omitempty"`
	DefaultStorageSize resource.Quantity             `json:"defaultStorageSize,omitempty"`
	DefaultShmSize     resource.Quantity             `json:"defaultShmSize,omitempty"`
	HealthMode         HealthMode                    `json:"healthMode,omitempty"`
	Health             ProbeSettings                 `json:"health,omitempty"`
	DefaultEnv         []corev1.EnvVar               `json:"defaultEnv,omitempty"`
	Capabilities       []string                      `json:"capabilities,omitempty"`
	ImagePullSecrets   []corev1.LocalObjectReference `json:"imagePullSecrets,omitempty"`
	AllowOverrides     TemplateOverrides             `json:"allowOverrides,omitempty"`
}

// KasmImageTemplateStatus defines the observed state of KasmImageTemplate.
type KasmImageTemplateStatus struct {
	// +listType=map
	// +listMapKey=type
	Conditions         []metav1.Condition `json:"conditions,omitempty"`
	ObservedGeneration int64              `json:"observedGeneration,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster

// KasmImageTemplate is the Schema for the kasmimagetemplates API
type KasmImageTemplate struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of KasmImageTemplate
	// +required
	Spec KasmImageTemplateSpec `json:"spec"`

	// status defines the observed state of KasmImageTemplate
	// +optional
	Status KasmImageTemplateStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// KasmImageTemplateList contains a list of KasmImageTemplate
type KasmImageTemplateList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []KasmImageTemplate `json:"items"`
}

func init() {
	SchemeBuilder.Register(&KasmImageTemplate{}, &KasmImageTemplateList{})
}
