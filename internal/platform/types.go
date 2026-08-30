package platform

import (
	"time"

	"context"
	"errors"

	corev1 "k8s.io/api/core/v1"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

var (
	ErrNotFound  = errors.New("resource not found")
	ErrConflict  = errors.New("resource conflict")
	ErrForbidden = errors.New("operation is forbidden")
	ErrInvalid   = errors.New("invalid input")
)

const RestartedAtAnnotation = kasmv1alpha1.RestartedAtAnnotation

type WorkspaceMetadataInput struct {
	Name            string `json:"name"`
	Namespace       string `json:"namespace"`
	CreateNamespace bool   `json:"createNamespace,omitempty"`
}

type WorkspaceCredentialMode string

const (
	CredentialModeRandom WorkspaceCredentialMode = "Random"
	CredentialModeCustom WorkspaceCredentialMode = "Custom"
)

type WorkspaceCredentialInput struct {
	Mode     WorkspaceCredentialMode `json:"mode,omitempty"`
	Password string                  `json:"password,omitempty"`
}

const MaxBatchCreateWorkspaces int32 = 200

type BatchWorkspaceMetadataInput struct {
	NamePrefix      string `json:"namePrefix"`
	Namespace       string `json:"namespace"`
	CreateNamespace bool   `json:"createNamespace,omitempty"`
	Count           int32  `json:"count"`
	StartIndex      int32  `json:"startIndex,omitempty"`
}

type CreateWorkspaceRequest struct {
	Metadata    WorkspaceMetadataInput         `json:"metadata"`
	Credentials WorkspaceCredentialInput       `json:"credentials,omitempty"`
	Spec        kasmv1alpha1.KasmWorkspaceSpec `json:"spec"`
}

type BatchCreateWorkspaceRequest struct {
	Metadata    BatchWorkspaceMetadataInput    `json:"metadata"`
	Credentials WorkspaceCredentialInput       `json:"credentials,omitempty"`
	Spec        kasmv1alpha1.KasmWorkspaceSpec `json:"spec"`
}

type BatchCreateWorkspaceResult struct {
	Workspaces []*kasmv1alpha1.KasmWorkspace `json:"workspaces"`
}

type UpdateWorkspaceRequest struct {
	Spec kasmv1alpha1.KasmWorkspaceSpec `json:"spec"`
}

type WorkspaceFilter struct {
	Namespace  string
	Phase      string
	Image      string
	AccessType string
	GPUOnly    bool
}

type WorkspaceSummary struct {
	Namespace    string                          `json:"namespace"`
	Name         string                          `json:"name"`
	DisplayName  string                          `json:"displayName,omitempty"`
	Image        string                          `json:"image"`
	Phase        kasmv1alpha1.WorkspacePhase     `json:"phase,omitempty"`
	AccessType   kasmv1alpha1.AccessType         `json:"accessType"`
	URL          string                          `json:"url,omitempty"`
	NodeName     string                          `json:"nodeName,omitempty"`
	NodePort     int32                           `json:"nodePort,omitempty"`
	RestartCount int32                           `json:"restartCount,omitempty"`
	GPU          kasmv1alpha1.GPUResources       `json:"gpu,omitempty"`
	Resources    kasmv1alpha1.WorkspaceResources `json:"resources,omitempty"`

	// Session reports live desktop occupancy. Nil means nobody is connected.
	Session *WorkspaceSessionView `json:"session,omitempty"`

	// LastSessionAt is when the last viewer disconnected. Zero means nobody has
	// ever opened this desktop, which is a different thing from having been idle
	// a long time and is worth showing as such.
	LastSessionAt time.Time `json:"lastSessionAt,omitempty"`

	// AccessLinkExpiresAt is when the most recently issued link stops working.
	// Zero means no link has been issued since the workspace was created.
	AccessLinkExpiresAt time.Time `json:"accessLinkExpiresAt,omitempty"`
}

// WorkspaceSessionView is the occupancy of one desktop as shown in the console.
//
// It deliberately carries no holder identifier: the portal has no user
// identities, and exposing the opaque per-browser token would suggest an
// identity that does not exist while handing out a value that grants nothing.
type WorkspaceSessionView struct {
	Active    bool      `json:"active"`
	StartedAt time.Time `json:"startedAt,omitempty"`
	LastSeen  time.Time `json:"lastSeen,omitempty"`
}

type WorkspaceDetail struct {
	Workspace *kasmv1alpha1.KasmWorkspace   `json:"workspace"`
	Pod       *corev1.Pod                   `json:"pod,omitempty"`
	Service   *corev1.Service               `json:"service,omitempty"`
	PVC       *corev1.PersistentVolumeClaim `json:"pvc,omitempty"`
	Events    []corev1.Event                `json:"events,omitempty"`
}

type ActionRequest struct {
	Action          string `json:"action"`
	TargetName      string `json:"targetName,omitempty"`
	TargetNamespace string `json:"targetNamespace,omitempty"`
}

type ActionResult struct {
	Action    string `json:"action"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Message   string `json:"message,omitempty"`
}

type WorkspaceCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type LogOptions struct {
	Container string
	TailLines int64
}

type PodLogReader interface {
	Read(context.Context, string, string, string, int64) (string, error)
}

type PodLogReaderFunc func(
	context.Context,
	string,
	string,
	string,
	int64,
) (string, error)

func (read PodLogReaderFunc) Read(
	ctx context.Context,
	namespace string,
	pod string,
	container string,
	tailLines int64,
) (string, error) {
	return read(ctx, namespace, pod, container, tailLines)
}

type WorkspaceService interface {
	List(context.Context, WorkspaceFilter) ([]WorkspaceSummary, error)
	Create(context.Context, CreateWorkspaceRequest) (*kasmv1alpha1.KasmWorkspace, error)
	BatchCreate(context.Context, BatchCreateWorkspaceRequest) (*BatchCreateWorkspaceResult, error)
	Get(context.Context, string, string) (*WorkspaceDetail, error)
	Update(context.Context, string, string, UpdateWorkspaceRequest) (*kasmv1alpha1.KasmWorkspace, error)
	Delete(context.Context, string, string) error
	Action(context.Context, string, string, ActionRequest) (*ActionResult, error)
	Credentials(context.Context, string, string) (WorkspaceCredentials, error)
	Logs(context.Context, string, string, LogOptions) (string, error)
}
