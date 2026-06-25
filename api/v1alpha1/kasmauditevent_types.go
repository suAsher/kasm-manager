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

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

type AuditObjectReference struct {
	APIVersion string `json:"apiVersion,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Namespace  string `json:"namespace,omitempty"`
	Name       string `json:"name,omitempty"`
	UID        string `json:"uid,omitempty"`
}

// KasmAuditEventSpec defines the desired state of KasmAuditEvent
type KasmAuditEventSpec struct {
	Actor     string               `json:"actor"`
	Timestamp metav1.Time          `json:"timestamp"`
	Action    string               `json:"action"`
	Object    AuditObjectReference `json:"object"`
	RequestID string               `json:"requestID,omitempty"`
	Result    string               `json:"result"`
	Summary   map[string]string    `json:"summary,omitempty"`
}

// KasmAuditEventStatus defines the observed state of KasmAuditEvent.
type KasmAuditEventStatus struct{}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster

// KasmAuditEvent is the Schema for the kasmauditevents API
type KasmAuditEvent struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of KasmAuditEvent
	// +required
	Spec KasmAuditEventSpec `json:"spec"`

	// status defines the observed state of KasmAuditEvent
	// +optional
	Status KasmAuditEventStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// KasmAuditEventList contains a list of KasmAuditEvent
type KasmAuditEventList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []KasmAuditEvent `json:"items"`
}

func init() {
	SchemeBuilder.Register(&KasmAuditEvent{}, &KasmAuditEventList{})
}
