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
	if workspace.Spec.Storage.StorageClassName != "ebs-ssd" {
		t.Fatalf("storage class = %q", workspace.Spec.Storage.StorageClassName)
	}
	if workspace.Spec.Access.Port != 6901 {
		t.Fatalf("port = %d", workspace.Spec.Access.Port)
	}
	if workspace.Spec.PodOptions.HomeMountPath != "/home/kasm-user" {
		t.Fatalf("home mount = %q", workspace.Spec.PodOptions.HomeMountPath)
	}
	if workspace.Spec.Resources.CPURequest.Cmp(resource.MustParse("500m")) != 0 {
		t.Fatalf("CPU request = %s", workspace.Spec.Resources.CPURequest.String())
	}
	if workspace.Spec.Resources.CPULimit.Cmp(resource.MustParse("2")) != 0 {
		t.Fatalf("CPU limit = %s", workspace.Spec.Resources.CPULimit.String())
	}
	if workspace.Spec.Resources.MemoryRequest.Cmp(resource.MustParse("1Gi")) != 0 {
		t.Fatalf("memory request = %s", workspace.Spec.Resources.MemoryRequest.String())
	}
	if workspace.Spec.Resources.MemoryLimit.Cmp(resource.MustParse("4Gi")) != 0 {
		t.Fatalf("memory limit = %s", workspace.Spec.Resources.MemoryLimit.String())
	}
}
