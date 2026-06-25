package builders

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

const (
	ManagedByLabel = "app.kubernetes.io/managed-by"
	WorkspaceLabel = "kasm.wellspiking.ai/workspace"
	ManagedByValue = "kasm-manager"
)

func CredentialsSecretName(workspace *kasmv1alpha1.KasmWorkspace) string {
	return workspace.Name + "-credentials"
}

func DataClaimName(workspace *kasmv1alpha1.KasmWorkspace) string {
	if workspace.Spec.Storage.ExistingClaimName != "" {
		return workspace.Spec.Storage.ExistingClaimName
	}
	return workspace.Name + "-data"
}

func labelsFor(workspace *kasmv1alpha1.KasmWorkspace) map[string]string {
	return map[string]string{
		"app.kubernetes.io/name":        "kasm-workspace",
		"app.kubernetes.io/instance":    workspace.Name,
		ManagedByLabel:                  ManagedByValue,
		WorkspaceLabel:                  workspace.Name,
		"kasm.wellspiking.ai/namespace": workspace.Namespace,
	}
}

func ownerReferenceFor(workspace *kasmv1alpha1.KasmWorkspace) metav1.OwnerReference {
	controller := true
	blockOwnerDeletion := true
	return metav1.OwnerReference{
		APIVersion:         kasmv1alpha1.GroupVersion.String(),
		Kind:               "KasmWorkspace",
		Name:               workspace.Name,
		UID:                workspace.UID,
		Controller:         &controller,
		BlockOwnerDeletion: &blockOwnerDeletion,
	}
}

func ownerReferencesFor(workspace *kasmv1alpha1.KasmWorkspace) []metav1.OwnerReference {
	return []metav1.OwnerReference{ownerReferenceFor(workspace)}
}

func int32Pointer(value int32) *int32 {
	return &value
}

func int64Pointer(value int64) *int64 {
	return &value
}

func boolPointer(value bool) *bool {
	return &value
}

func stringPointer(value string) *string {
	return &value
}
