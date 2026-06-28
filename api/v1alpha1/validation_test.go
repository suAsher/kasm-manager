package v1alpha1

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

func TestValidateWorkspaceRejectsUnsafeInputs(t *testing.T) {
	tests := []struct {
		name string
		edit func(*KasmWorkspace)
		want string
	}{
		{
			name: "reserved environment variable",
			edit: func(workspace *KasmWorkspace) {
				workspace.Spec.Env = []corev1.EnvVar{{Name: "VNC_PW", Value: "leak"}}
			},
			want: "VNC_PW is managed by the platform",
		},
		{
			name: "negative GPU count",
			edit: func(workspace *KasmWorkspace) {
				workspace.Spec.Resources.GPU.Count = -1
			},
			want: "GPU count must not be negative",
		},
		{
			name: "node port below configured range",
			edit: func(workspace *KasmWorkspace) {
				workspace.Spec.Access.Type = AccessTypeNodePort
				workspace.Spec.Access.NodePort = 29999
			},
			want: "nodePort must be between 30000 and 32767",
		},
		{
			name: "CPU request greater than limit",
			edit: func(workspace *KasmWorkspace) {
				workspace.Spec.Resources.CPURequest = resource.MustParse("3")
				workspace.Spec.Resources.CPULimit = resource.MustParse("2")
			},
			want: "CPU request must not exceed limit",
		},
		{
			name: "Ingress without hostname",
			edit: func(workspace *KasmWorkspace) {
				workspace.Spec.Access.Type = AccessTypeIngress
				workspace.Spec.Access.Hostname = ""
			},
			want: "hostname is required for Ingress access",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			workspace := validWorkspace()
			test.edit(workspace)

			err := ValidateWorkspace(workspace, DefaultLimits())
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestValidateWorkspaceAcceptsValidConfiguration(t *testing.T) {
	if err := ValidateWorkspace(validWorkspace(), DefaultLimits()); err != nil {
		t.Fatalf("ValidateWorkspace() error = %v", err)
	}
}

func TestValidateWorkspaceAllowsOmittedCPUAndMemoryResources(t *testing.T) {
	workspace := validWorkspace()
	workspace.Spec.Resources.CPURequest = resource.Quantity{}
	workspace.Spec.Resources.CPULimit = resource.Quantity{}
	workspace.Spec.Resources.MemoryRequest = resource.Quantity{}
	workspace.Spec.Resources.MemoryLimit = resource.Quantity{}

	if err := ValidateWorkspace(workspace, DefaultLimits()); err != nil {
		t.Fatalf("ValidateWorkspace() error = %v", err)
	}
}

func TestValidateWorkspaceAcceptsLoadBalancerAccess(t *testing.T) {
	workspace := validWorkspace()
	workspace.Spec.Access.Type = AccessTypeLoadBalancer

	if err := ValidateWorkspace(workspace, DefaultLimits()); err != nil {
		t.Fatalf("ValidateWorkspace() error = %v", err)
	}
}

func TestValidateWorkspaceRejectsInvalidConfiguration(t *testing.T) {
	tests := []struct {
		name string
		edit func(*KasmWorkspace)
		want string
	}{
		{"invalid name", func(workspace *KasmWorkspace) {
			workspace.Name = "_bad"
		}, "invalid workspace name"},
		{"invalid namespace", func(workspace *KasmWorkspace) {
			workspace.Namespace = "Bad_Namespace"
		}, "invalid namespace"},
		{"missing image", func(workspace *KasmWorkspace) {
			workspace.Spec.Image.Repository = ""
		}, "image repository is required"},
		{"invalid image", func(workspace *KasmWorkspace) {
			workspace.Spec.Image.Repository = "bad image"
		}, "image repository is invalid"},
		{"invalid pull policy", func(workspace *KasmWorkspace) {
			workspace.Spec.Image.PullPolicy = "Sometimes"
		}, "unsupported image pull policy"},
		{"invalid desired state", func(workspace *KasmWorkspace) {
			workspace.Spec.DesiredState = "Paused"
		}, "unsupported desired state"},
		{"invalid health mode", func(workspace *KasmWorkspace) {
			workspace.Spec.HealthMode = "Unknown"
		}, "unsupported health mode"},
		{"memory request greater than limit", func(workspace *KasmWorkspace) {
			workspace.Spec.Resources.MemoryRequest = resource.MustParse("5Gi")
		}, "memory request must not exceed limit"},
		{"CPU over cluster limit", func(workspace *KasmWorkspace) {
			workspace.Spec.Resources.CPULimit = resource.MustParse("17")
		}, "CPU limit must not exceed 16"},
		{"GPU over cluster limit", func(workspace *KasmWorkspace) {
			workspace.Spec.Resources.GPU.Count = 9
		}, "GPU count must not exceed 8"},
		{"missing GPU resource name", func(workspace *KasmWorkspace) {
			workspace.Spec.Resources.GPU.Count = 1
			workspace.Spec.Resources.GPU.ResourceName = ""
		}, "GPU resource name is required"},
		{"missing storage class", func(workspace *KasmWorkspace) {
			workspace.Spec.Storage.StorageClassName = ""
		}, "storageClassName is required"},
		{"invalid existing claim", func(workspace *KasmWorkspace) {
			workspace.Spec.Storage.ExistingClaimName = "_bad"
		}, "invalid existing claim name"},
		{"disk below cluster limit", func(workspace *KasmWorkspace) {
			workspace.Spec.Storage.Size = resource.MustParse("512Mi")
		}, "disk size must be at least 1Gi"},
		{"invalid container port", func(workspace *KasmWorkspace) {
			workspace.Spec.Access.Port = 0
		}, "container port must be between 1 and 65535"},
		{"node port above configured range", func(workspace *KasmWorkspace) {
			workspace.Spec.Access.NodePort = 32768
		}, "nodePort must be between 30000 and 32767"},
		{"invalid Ingress hostname", func(workspace *KasmWorkspace) {
			workspace.Spec.Access.Type = AccessTypeIngress
			workspace.Spec.Access.Hostname = "Bad_Host"
		}, "invalid Ingress hostname"},
		{"unsupported access type", func(workspace *KasmWorkspace) {
			workspace.Spec.Access.Type = "ExternalName"
		}, "unsupported access type"},
		{"invalid environment variable", func(workspace *KasmWorkspace) {
			workspace.Spec.Env = []corev1.EnvVar{{Name: "BAD=NAME", Value: "value"}}
		}, "invalid environment variable"},
		{"duplicate environment variable", func(workspace *KasmWorkspace) {
			workspace.Spec.Env = []corev1.EnvVar{
				{Name: "HTTP_PROXY", Value: "first"},
				{Name: "HTTP_PROXY", Value: "second"},
			}
		}, "is duplicated"},
		{"relative home mount", func(workspace *KasmWorkspace) {
			workspace.Spec.PodOptions.HomeMountPath = "home/kasm-user"
		}, "home mount path must be absolute"},
		{"zero shared memory", func(workspace *KasmWorkspace) {
			workspace.Spec.PodOptions.ShmSize = resource.Quantity{}
		}, "/dev/shm size must be greater than zero"},
		{"unsupported adoption mode", func(workspace *KasmWorkspace) {
			workspace.Spec.Adoption = &WorkspaceAdoption{Mode: "TakeOver"}
		}, "unsupported adoption mode"},
		{"adoption without source Deployment", func(workspace *KasmWorkspace) {
			workspace.Spec.Adoption = &WorkspaceAdoption{Mode: "ImportCurrent"}
		}, "source Deployment is required"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			workspace := validWorkspace()
			test.edit(workspace)

			err := ValidateWorkspace(workspace, DefaultLimits())
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestValidateWorkspaceRejectsNil(t *testing.T) {
	if err := ValidateWorkspace(nil, DefaultLimits()); err == nil {
		t.Fatal("expected nil workspace to be rejected")
	}
}

func TestValidateStorageResizeRejectsShrink(t *testing.T) {
	err := ValidateStorageResize(resource.MustParse("20Gi"), resource.MustParse("10Gi"))
	if err == nil || !strings.Contains(err.Error(), "persistent volumes cannot be shrunk") {
		t.Fatalf("error = %v", err)
	}
}

func TestValidateStorageResizeAllowsExpansion(t *testing.T) {
	if err := ValidateStorageResize(resource.MustParse("20Gi"), resource.MustParse("30Gi")); err != nil {
		t.Fatalf("ValidateStorageResize() error = %v", err)
	}
}

func validWorkspace() *KasmWorkspace {
	return &KasmWorkspace{
		Spec: KasmWorkspaceSpec{
			Image: ImageSpec{
				Repository: "harbor.wellspiking.ai/hub/kasmweb/chromium@sha256:511af8e5f326e6eac84e7659a0bca831762d4f1a4effa3d60cd1d72ffe7a3af2",
				PullPolicy: corev1.PullIfNotPresent,
			},
			DesiredState: DesiredStateRunning,
			Resources: WorkspaceResources{
				CPURequest:    resource.MustParse("500m"),
				CPULimit:      resource.MustParse("2"),
				MemoryRequest: resource.MustParse("1Gi"),
				MemoryLimit:   resource.MustParse("4Gi"),
				GPU: GPUResources{
					ResourceName: "nvidia.com/gpu",
				},
			},
			Storage: WorkspaceStorage{
				Enabled:          true,
				StorageClassName: "ebs-ssd",
				Size:             resource.MustParse("20Gi"),
			},
			Access: WorkspaceAccess{
				Type: AccessTypeNodePort,
				Port: 6901,
			},
			HealthMode: HealthModeCompatible,
			PodOptions: WorkspacePodOptions{
				ShmSize:       resource.MustParse("1Gi"),
				HomeMountPath: "/home/kasm-user",
			},
		},
	}
}
