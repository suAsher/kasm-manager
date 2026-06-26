package discovery

import (
	"reflect"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func TestScannerFindsKasmDeploymentWithoutMutatingIt(t *testing.T) {
	deployment := deploymentWithImageAndPort(
		"harbor.wellspiking.ai/hub/kasmweb/chromium@sha256:abc",
		6901,
	)
	deployment.Spec.Template.Spec.Containers[0].Env = []corev1.EnvVar{{
		Name:  "VNC_PW",
		Value: "must-not-leak",
	}}
	before := deployment.DeepCopy()

	result := ScanDeployment(deployment, nil, nil)

	if !result.Candidate || result.ReadOnlyReason != "" {
		t.Fatalf("result = %#v", result)
	}
	if !reflect.DeepEqual(deployment, before) {
		t.Fatal("scanner mutated Deployment")
	}
	if result.Deployment.Spec.Template.Spec.Containers[0].Env[0].Value != "[REDACTED]" {
		t.Fatalf("sensitive environment leaked: %#v", result.Deployment.Spec.Template.Spec.Containers[0].Env)
	}
}

func TestScannerCorrelatesServiceIngressPVCAndSecret(t *testing.T) {
	deployment := deploymentWithImageAndPort("kasmweb/chromium:1.0", 6901)
	deployment.Spec.Template.Spec.Volumes = []corev1.Volume{{
		Name: "home",
		VolumeSource: corev1.VolumeSource{
			PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
				ClaimName: "browser-home",
			},
		},
	}}
	deployment.Spec.Template.Spec.Containers[0].EnvFrom = []corev1.EnvFromSource{{
		SecretRef: &corev1.SecretEnvSource{
			LocalObjectReference: corev1.LocalObjectReference{Name: "browser-credentials"},
		},
	}}
	service := corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "browser", Namespace: "team-a"},
		Spec: corev1.ServiceSpec{
			Selector: map[string]string{"app": "browser"},
			Type:     corev1.ServiceTypeNodePort,
			Ports: []corev1.ServicePort{{
				Port:       6901,
				TargetPort: intstr.FromInt(6901),
				NodePort:   30901,
			}},
		},
	}
	pathType := networkingv1.PathTypePrefix
	ingress := networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: "browser", Namespace: "team-a"},
		Spec: networkingv1.IngressSpec{
			Rules: []networkingv1.IngressRule{{
				Host: "browser.example.com",
				IngressRuleValue: networkingv1.IngressRuleValue{
					HTTP: &networkingv1.HTTPIngressRuleValue{
						Paths: []networkingv1.HTTPIngressPath{{
							Path:     "/",
							PathType: &pathType,
							Backend: networkingv1.IngressBackend{
								Service: &networkingv1.IngressServiceBackend{
									Name: "browser",
									Port: networkingv1.ServiceBackendPort{Number: 6901},
								},
							},
						}},
					},
				},
			}},
		},
	}
	resources := &RelatedResources{
		Services:  []corev1.Service{service},
		Ingresses: []networkingv1.Ingress{ingress},
	}

	result := ScanDeployment(deployment, resources, nil)

	if result.Service == nil || result.Service.Name != "browser" ||
		result.Ingress == nil || result.Ingress.Name != "browser" ||
		len(result.PersistentVolumeClaims) != 1 ||
		result.PersistentVolumeClaims[0] != "browser-home" ||
		len(result.Secrets) != 1 ||
		result.Secrets[0] != "browser-credentials" {
		t.Fatalf("result = %#v", result)
	}
}

func TestScannerRequiresExplicitLabelOrMatchingImageAndPort(t *testing.T) {
	notKasm := deploymentWithImageAndPort("example/other:latest", 6901)
	if result := ScanDeployment(notKasm, nil, nil); result.Candidate {
		t.Fatalf("unexpected candidate = %#v", result)
	}

	explicit := deploymentWithImageAndPort("example/other:latest", 8080)
	explicit.Labels = map[string]string{DiscoveryLabel: "true"}
	if result := ScanDeployment(explicit, nil, nil); !result.Candidate {
		t.Fatalf("explicit candidate was rejected: %#v", result)
	}

	managed := deploymentWithImageAndPort("kasmweb/chromium:latest", 6901)
	managed.Labels = map[string]string{"app.kubernetes.io/managed-by": "kasm-manager"}
	result := ScanDeployment(managed, nil, nil)
	if result.Candidate || result.ReadOnlyReason != "already managed" {
		t.Fatalf("managed result = %#v", result)
	}
}

func TestBuildAdoptionPlanPreservesRuntimeConfiguration(t *testing.T) {
	deployment := deploymentWithImageAndPort("kasmweb/chromium:1.0", 6901)
	deployment.UID = types.UID("deployment-uid")
	deployment.ResourceVersion = "12"
	deployment.Spec.Template.Spec.Containers[0].Resources.Requests = corev1.ResourceList{
		corev1.ResourceCPU:    resource.MustParse("2"),
		corev1.ResourceMemory: resource.MustParse("4Gi"),
	}
	result := ScanDeployment(deployment, nil, nil)

	plan := BuildAdoptionPlan(result, "adopted-browser")

	if len(plan.Blockers) != 0 ||
		plan.Workspace.Name != "adopted-browser" ||
		plan.Workspace.Namespace != "team-a" ||
		plan.Workspace.Spec.Adoption == nil ||
		plan.Workspace.Spec.Adoption.Mode != "ImportCurrent" ||
		plan.Workspace.Spec.Adoption.SourceDeploymentName != "browser" ||
		plan.Workspace.Spec.Image.Repository != "kasmweb/chromium:1.0" ||
		len(plan.Resources) != 1 ||
		plan.Resources[0].UID != types.UID("deployment-uid") ||
		plan.Resources[0].ResourceVersion != "12" {
		t.Fatalf("plan = %#v", plan)
	}
}

func TestBuildAdoptionPlanUsesIngressAndDropsSensitiveEnvironment(t *testing.T) {
	deployment := deploymentWithImageAndPort("custom/browser:1.0", 6901)
	deployment.Labels = map[string]string{DiscoveryLabel: "true"}
	deployment.Spec.Template.Spec.Containers[0].Env = []corev1.EnvVar{
		{Name: "HTTP_PROXY", Value: "http://proxy.example.com"},
		{Name: "ACCESS_TOKEN", Value: "must-not-leak"},
	}
	className := "nginx"
	result := ScanDeployment(deployment, &RelatedResources{
		Services: []corev1.Service{{
			ObjectMeta: metav1.ObjectMeta{Name: "browser", Namespace: "team-a"},
			Spec: corev1.ServiceSpec{
				Selector: map[string]string{"app": "browser"},
			},
		}},
		Ingresses: []networkingv1.Ingress{{
			ObjectMeta: metav1.ObjectMeta{Name: "browser", Namespace: "team-a"},
			Spec: networkingv1.IngressSpec{
				IngressClassName: &className,
				TLS: []networkingv1.IngressTLS{{
					Hosts:      []string{"browser.example.com"},
					SecretName: "workspace-tls",
				}},
				Rules: []networkingv1.IngressRule{{
					Host: "browser.example.com",
					IngressRuleValue: networkingv1.IngressRuleValue{
						HTTP: &networkingv1.HTTPIngressRuleValue{
							Paths: []networkingv1.HTTPIngressPath{{
								Backend: networkingv1.IngressBackend{
									Service: &networkingv1.IngressServiceBackend{Name: "browser"},
								},
							}},
						},
					},
				}},
			},
		}},
	}, nil)

	plan := BuildAdoptionPlan(result, "browser")

	if plan.Workspace.Spec.Access.Type != "Ingress" ||
		plan.Workspace.Spec.Access.Hostname != "browser.example.com" ||
		plan.Workspace.Spec.Access.IngressClassName != "nginx" ||
		plan.Workspace.Spec.Access.TLSSecretName != "workspace-tls" ||
		len(plan.Workspace.Spec.Env) != 1 ||
		plan.Workspace.Spec.Env[0].Name != "HTTP_PROXY" {
		t.Fatalf("plan = %#v", plan)
	}
}

func TestDiscoveryHandlesBlockersCustomPrefixesAndSecretReferences(t *testing.T) {
	if result := ScanDeployment(nil, nil, nil); result.Candidate ||
		result.ReadOnlyReason == "" {
		t.Fatalf("nil result = %#v", result)
	}
	empty := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "empty",
			Namespace: "team-a",
			Labels:    map[string]string{DiscoveryLabel: "true"},
		},
	}
	emptyResult := ScanDeployment(empty, nil, nil)
	if plan := BuildAdoptionPlan(emptyResult, "empty"); len(plan.Blockers) == 0 {
		t.Fatalf("empty deployment plan = %#v", plan)
	}
	if plan := BuildAdoptionPlan(emptyResult, ""); len(plan.Blockers) == 0 {
		t.Fatalf("missing name plan = %#v", plan)
	}

	custom := deploymentWithImageAndPort("registry.example.com/desktop/browser:1", 6901)
	container := &custom.Spec.Template.Spec.Containers[0]
	container.Env = []corev1.EnvVar{{
		Name: "REGISTRY_TOKEN",
		ValueFrom: &corev1.EnvVarSource{
			SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: "registry-secret"},
				Key:                  "token",
			},
		},
	}}
	custom.Spec.Template.Spec.ImagePullSecrets = []corev1.LocalObjectReference{{Name: "pull-secret"}}
	result := ScanDeployment(custom, nil, []string{"desktop/"})
	if !result.Candidate ||
		len(result.Secrets) != 2 ||
		result.Secrets[0] != "pull-secret" ||
		result.Secrets[1] != "registry-secret" {
		t.Fatalf("custom result = %#v", result)
	}
}

func deploymentWithImageAndPort(image string, port int32) *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "browser", Namespace: "team-a"},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "browser"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "browser"}},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Name:  "kasm",
						Image: image,
						Ports: []corev1.ContainerPort{{ContainerPort: port}},
					}},
				},
			},
		},
	}
}
