package v1alpha1

import "testing"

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
}
