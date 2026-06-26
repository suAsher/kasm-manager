package controller

import (
	"context"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/builders"
)

func TestAdoptedDeploymentPreservesPodSpecAndAppliesLifecycleState(t *testing.T) {
	workspace := adoptedWorkspaceFixture()
	workspace.Spec.DesiredState = kasmv1alpha1.DesiredStateStopped
	workspace.Annotations = map[string]string{
		kasmv1alpha1.RestartedAtAnnotation: "2026-06-25T12:00:00Z",
	}
	replicas := int32(1)
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "browser",
			Namespace:       "team-a",
			Labels:          managedAdoptionLabels("browser"),
			OwnerReferences: adoptedOwnerReference(workspace),
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "legacy"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "legacy"}},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Name:    "legacy",
						Image:   "legacy/chromium:1",
						Command: []string{"/custom-entrypoint"},
					}},
				},
			},
		},
	}
	reconciler, k8sClient := adoptedTestReconciler(t, deployment)

	if err := reconciler.ensureDeployment(context.Background(), workspace); err != nil {
		t.Fatalf("ensureDeployment() error = %v", err)
	}
	current := &appsv1.Deployment{}
	if err := k8sClient.Get(context.Background(), client.ObjectKeyFromObject(deployment), current); err != nil {
		t.Fatalf("get Deployment: %v", err)
	}
	if current.Spec.Replicas == nil || *current.Spec.Replicas != 0 ||
		current.Spec.Template.Spec.Containers[0].Image != "legacy/chromium:1" ||
		current.Spec.Template.Spec.Containers[0].Command[0] != "/custom-entrypoint" ||
		current.Spec.Template.Annotations[kasmv1alpha1.RestartedAtAnnotation] == "" {
		t.Fatalf("adopted Deployment was not preserved: %#v", current.Spec)
	}
}

func TestAdoptedServiceAndCredentialsUseSourceNames(t *testing.T) {
	workspace := adoptedWorkspaceFixture()
	service := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "legacy-service",
			Namespace:       "team-a",
			Labels:          managedAdoptionLabels("browser"),
			OwnerReferences: adoptedOwnerReference(workspace),
		},
		Spec: corev1.ServiceSpec{
			Type: corev1.ServiceTypeNodePort,
			Ports: []corev1.ServicePort{{
				Port:     6901,
				NodePort: 30901,
			}},
		},
	}
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "legacy-secret",
			Namespace:       "team-a",
			Labels:          managedAdoptionLabels("browser"),
			OwnerReferences: adoptedOwnerReference(workspace),
		},
		Data: map[string][]byte{"VNC_PW": []byte("legacy-value")},
	}
	reconciler, k8sClient := adoptedTestReconciler(t, service, secret)

	if err := reconciler.ensureService(context.Background(), workspace); err != nil {
		t.Fatalf("ensureService() error = %v", err)
	}
	if err := reconciler.ensureCredentials(context.Background(), workspace); err != nil {
		t.Fatalf("ensureCredentials() error = %v", err)
	}
	current := &corev1.Service{}
	if err := k8sClient.Get(context.Background(), client.ObjectKeyFromObject(service), current); err != nil {
		t.Fatalf("get Service: %v", err)
	}
	if current.Spec.Ports[0].NodePort != 30901 {
		t.Fatalf("source Service was overwritten: %#v", current.Spec)
	}
	standardSecret := &corev1.Secret{}
	err := k8sClient.Get(
		context.Background(),
		types.NamespacedName{Namespace: "team-a", Name: "browser-credentials"},
		standardSecret,
	)
	if err == nil {
		t.Fatalf("unexpected standard Secret was created: %#v", standardSecret)
	}
}

func adoptedWorkspaceFixture() *kasmv1alpha1.KasmWorkspace {
	workspace := &kasmv1alpha1.KasmWorkspace{
		TypeMeta: metav1.TypeMeta{
			APIVersion: kasmv1alpha1.GroupVersion.String(),
			Kind:       "KasmWorkspace",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      "browser",
			Namespace: "team-a",
			UID:       types.UID("workspace-uid"),
		},
		Spec: kasmv1alpha1.KasmWorkspaceSpec{
			Image: kasmv1alpha1.ImageSpec{Repository: "normalized/chromium:2"},
			Adoption: &kasmv1alpha1.WorkspaceAdoption{
				Mode:                 "ImportCurrent",
				SourceDeploymentName: "browser",
				SourceServiceName:    "legacy-service",
				SourceSecretName:     "legacy-secret",
			},
		},
	}
	workspace.ApplyDefaults()
	return workspace
}

func adoptedTestReconciler(
	t *testing.T,
	objects ...client.Object,
) (*KasmWorkspaceReconciler, client.Client) {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatalf("add core scheme: %v", err)
	}
	if err := appsv1.AddToScheme(scheme); err != nil {
		t.Fatalf("add apps scheme: %v", err)
	}
	if err := kasmv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatalf("add Kasm scheme: %v", err)
	}
	k8sClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
	return &KasmWorkspaceReconciler{Client: k8sClient, Scheme: scheme}, k8sClient
}

func managedAdoptionLabels(workspace string) map[string]string {
	return map[string]string{
		builders.ManagedByLabel: builders.ManagedByValue,
		builders.WorkspaceLabel: workspace,
	}
}

func adoptedOwnerReference(workspace *kasmv1alpha1.KasmWorkspace) []metav1.OwnerReference {
	controller := true
	return []metav1.OwnerReference{{
		APIVersion: kasmv1alpha1.GroupVersion.String(),
		Kind:       "KasmWorkspace",
		Name:       workspace.Name,
		UID:        workspace.UID,
		Controller: &controller,
	}}
}
