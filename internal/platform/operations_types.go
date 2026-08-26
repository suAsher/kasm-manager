package platform

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/discovery"
)

type TemplateRequest struct {
	Name string                             `json:"name,omitempty"`
	Spec kasmv1alpha1.KasmImageTemplateSpec `json:"spec"`
}

type VolumeResizeRequest struct {
	Size resource.Quantity `json:"size"`
}

type VolumeDeleteRequest struct {
	ConfirmName string `json:"confirmName"`
}

type NamespaceSummary struct {
	Name  string                `json:"name"`
	Phase corev1.NamespacePhase `json:"phase"`
}

type ClusterCapabilities struct {
	GPUResourceName string   `json:"gpuResourceName"`
	GPUAllocatable  int64    `json:"gpuAllocatable"`
	StorageClasses  []string `json:"storageClasses"`
	IngressClasses  []string `json:"ingressClasses"`
	RuntimeClasses  []string `json:"runtimeClasses"`
}

type AdoptionRequest struct {
	Namespace     string                       `json:"namespace"`
	Deployment    string                       `json:"deployment"`
	TargetName    string                       `json:"targetName"`
	Confirm       bool                         `json:"confirm,omitempty"`
	ExpectedState []discovery.ResourceSnapshot `json:"expectedState,omitempty"`
}

type OperationsService interface {
	ListTemplates(context.Context) ([]kasmv1alpha1.KasmImageTemplate, error)
	CreateTemplate(context.Context, TemplateRequest) (*kasmv1alpha1.KasmImageTemplate, error)
	UpdateTemplate(context.Context, string, TemplateRequest) (*kasmv1alpha1.KasmImageTemplate, error)
	DeleteTemplate(context.Context, string) error
	ListVolumes(context.Context, string) ([]corev1.PersistentVolumeClaim, error)
	ResizeVolume(context.Context, string, string, resource.Quantity) (*corev1.PersistentVolumeClaim, error)
	DeleteVolume(context.Context, string, string, string) error
	Discover(context.Context, string) ([]discovery.ScanResult, error)
	AdoptionPlan(context.Context, AdoptionRequest) (*discovery.AdoptionPlan, error)
	ListNamespaces(context.Context) ([]NamespaceSummary, error)
	Capabilities(context.Context) (*ClusterCapabilities, error)
	NodeAlerts(context.Context) ([]NodeAlert, error)
	GetSettings(context.Context) (*kasmv1alpha1.KasmClusterConfig, error)
	UpdateSettings(context.Context, kasmv1alpha1.KasmClusterConfigSpec) (*kasmv1alpha1.KasmClusterConfig, error)
	ListAuditEvents(context.Context, int) ([]kasmv1alpha1.KasmAuditEvent, error)
}
