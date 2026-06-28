package v1alpha1

import (
	"testing"

	"k8s.io/apimachinery/pkg/api/resource"
)

func TestKasmWorkspaceDefaultsAreStable(t *testing.T) {
	workspace := &KasmWorkspace{}

	workspace.ApplyDefaults()

	if workspace.Spec.DesiredState != DesiredStateRunning {
		t.Fatalf("desired state = %q", workspace.Spec.DesiredState)
	}
	if workspace.Spec.Storage.StorageClassName != "" {
		t.Fatalf("storage class = %q", workspace.Spec.Storage.StorageClassName)
	}
	if !workspace.Spec.Storage.Size.IsZero() {
		t.Fatalf("storage size = %s", workspace.Spec.Storage.Size.String())
	}
	if workspace.Spec.Access.Port != 6901 {
		t.Fatalf("port = %d", workspace.Spec.Access.Port)
	}
	if workspace.Spec.PodOptions.HomeMountPath != "/home/kasm-user" {
		t.Fatalf("home mount = %q", workspace.Spec.PodOptions.HomeMountPath)
	}
	if !workspace.Spec.Resources.CPURequest.IsZero() {
		t.Fatalf("CPU request = %s", workspace.Spec.Resources.CPURequest.String())
	}
	if !workspace.Spec.Resources.CPULimit.IsZero() {
		t.Fatalf("CPU limit = %s", workspace.Spec.Resources.CPULimit.String())
	}
	if !workspace.Spec.Resources.MemoryRequest.IsZero() {
		t.Fatalf("memory request = %s", workspace.Spec.Resources.MemoryRequest.String())
	}
	if !workspace.Spec.Resources.MemoryLimit.IsZero() {
		t.Fatalf("memory limit = %s", workspace.Spec.Resources.MemoryLimit.String())
	}
}

func TestKasmWorkspaceDefaultsStorageOnlyWhenNewPVCIsEnabled(t *testing.T) {
	workspace := &KasmWorkspace{
		Spec: KasmWorkspaceSpec{
			Storage: WorkspaceStorage{Enabled: true},
		},
	}

	workspace.ApplyDefaults()

	if workspace.Spec.Storage.StorageClassName != "ebs-ssd" {
		t.Fatalf("storage class = %q", workspace.Spec.Storage.StorageClassName)
	}
	if workspace.Spec.Storage.Size.Cmp(resource.MustParse("20Gi")) != 0 {
		t.Fatalf("storage size = %s", workspace.Spec.Storage.Size.String())
	}
}

func TestKasmWorkspaceDefaultsDoNotFillExistingPVCStorage(t *testing.T) {
	workspace := &KasmWorkspace{
		Spec: KasmWorkspaceSpec{
			Storage: WorkspaceStorage{
				Enabled:           true,
				ExistingClaimName: "retained-home",
			},
		},
	}

	workspace.ApplyDefaults()

	if workspace.Spec.Storage.StorageClassName != "" {
		t.Fatalf("storage class = %q", workspace.Spec.Storage.StorageClassName)
	}
	if !workspace.Spec.Storage.Size.IsZero() {
		t.Fatalf("storage size = %s", workspace.Spec.Storage.Size.String())
	}
}
