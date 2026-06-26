package platform

import (
	"context"
	"errors"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	nodev1 "k8s.io/api/node/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/discovery"
)

func TestOperationsManagerTemplatesCRUD(t *testing.T) {
	k8sClient := newPlatformFakeClient(t)
	manager := newTestWorkspaceManager(k8sClient, nil)
	ctx := WithActor(context.Background(), "admin")
	spec := kasmv1alpha1.KasmImageTemplateSpec{
		Image: kasmv1alpha1.ImageSpec{Repository: "kasmweb/chromium:1.0"},
	}

	created, err := manager.CreateTemplate(ctx, TemplateRequest{Name: "chromium", Spec: spec})
	if err != nil {
		t.Fatalf("CreateTemplate() error = %v", err)
	}
	if created.Name != "chromium" {
		t.Fatalf("created template = %#v", created)
	}
	templates, err := manager.ListTemplates(ctx)
	if err != nil || len(templates) != 1 {
		t.Fatalf("ListTemplates() templates=%#v error=%v", templates, err)
	}
	spec.Description = "Managed Chromium"
	updated, err := manager.UpdateTemplate(ctx, "chromium", TemplateRequest{Spec: spec})
	if err != nil || updated.Spec.Description != "Managed Chromium" {
		t.Fatalf("UpdateTemplate() template=%#v error=%v", updated, err)
	}
	if err := manager.DeleteTemplate(ctx, "chromium"); err != nil {
		t.Fatalf("DeleteTemplate() error = %v", err)
	}
}

func TestOperationsManagerVolumesResizeAndConfirmedDelete(t *testing.T) {
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "browser-data",
			Namespace: "team-a",
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{
					corev1.ResourceStorage: resource.MustParse("20Gi"),
				},
			},
		},
	}
	k8sClient := newPlatformFakeClient(t, pvc)
	manager := newTestWorkspaceManager(k8sClient, nil)

	volumes, err := manager.ListVolumes(context.Background(), "team-a")
	if err != nil || len(volumes) != 1 {
		t.Fatalf("ListVolumes() volumes=%#v error=%v", volumes, err)
	}
	allVolumes, err := manager.ListVolumes(context.Background(), "")
	if err != nil || len(allVolumes) != 1 {
		t.Fatalf("cluster ListVolumes() volumes=%#v error=%v", allVolumes, err)
	}
	if _, err := manager.ResizeVolume(
		context.Background(),
		"team-a",
		"browser-data",
		resource.MustParse("10Gi"),
	); !errors.Is(err, ErrInvalid) {
		t.Fatalf("shrink error = %v", err)
	}
	resized, err := manager.ResizeVolume(
		context.Background(),
		"team-a",
		"browser-data",
		resource.MustParse("30Gi"),
	)
	if err != nil || resized.Spec.Resources.Requests.Storage().Cmp(resource.MustParse("30Gi")) != 0 {
		t.Fatalf("ResizeVolume() pvc=%#v error=%v", resized, err)
	}
	if err := manager.DeleteVolume(
		context.Background(),
		"team-a",
		"browser-data",
		"wrong-name",
	); !errors.Is(err, ErrInvalid) {
		t.Fatalf("delete confirmation error = %v", err)
	}
	if err := manager.DeleteVolume(
		context.Background(),
		"team-a",
		"browser-data",
		"browser-data",
	); err != nil {
		t.Fatalf("DeleteVolume() error = %v", err)
	}
}

func TestOperationsManagerCapabilitiesAndNamespaces(t *testing.T) {
	namespace := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: "team-a"},
		Status:     corev1.NamespaceStatus{Phase: corev1.NamespaceActive},
	}
	gpuNode := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: "gpu-node"},
		Status: corev1.NodeStatus{
			Allocatable: corev1.ResourceList{
				corev1.ResourceName("nvidia.com/gpu"): resource.MustParse("4"),
			},
		},
	}
	storageClass := &storagev1.StorageClass{
		ObjectMeta:  metav1.ObjectMeta{Name: "ebs-ssd"},
		Provisioner: "ebs.csi.volcengine.com",
	}
	ingressClass := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: "nginx"},
	}
	runtimeClass := &nodev1.RuntimeClass{
		ObjectMeta: metav1.ObjectMeta{Name: "nvidia"},
		Handler:    "nvidia",
	}
	manager := newTestWorkspaceManager(
		newPlatformFakeClient(t, namespace, gpuNode, storageClass, ingressClass, runtimeClass),
		nil,
	)

	namespaces, err := manager.ListNamespaces(context.Background())
	if err != nil || len(namespaces) != 1 || namespaces[0].Name != "team-a" {
		t.Fatalf("ListNamespaces() namespaces=%#v error=%v", namespaces, err)
	}
	capabilities, err := manager.Capabilities(context.Background())
	if err != nil {
		t.Fatalf("Capabilities() error = %v", err)
	}
	if capabilities.GPUAllocatable != 4 ||
		len(capabilities.StorageClasses) != 1 ||
		capabilities.StorageClasses[0] != "ebs-ssd" ||
		len(capabilities.IngressClasses) != 1 ||
		len(capabilities.RuntimeClasses) != 1 {
		t.Fatalf("capabilities = %#v", capabilities)
	}
}

func TestOperationsManagerSettingsAndAuditList(t *testing.T) {
	older := &kasmv1alpha1.KasmAuditEvent{
		ObjectMeta: metav1.ObjectMeta{Name: "older"},
		Spec: kasmv1alpha1.KasmAuditEventSpec{
			Actor:     "admin",
			Timestamp: metav1.NewTime(time.Date(2026, 6, 25, 1, 0, 0, 0, time.UTC)),
			Action:    "workspace.create",
			Result:    "success",
			Summary:   map[string]string{"password": "must-not-leak", "namespace": "team-a"},
		},
	}
	newer := older.DeepCopy()
	newer.Name = "newer"
	newer.Spec.Timestamp = metav1.NewTime(time.Date(2026, 6, 25, 2, 0, 0, 0, time.UTC))
	manager := newTestWorkspaceManager(newPlatformFakeClient(t, older, newer), nil)

	settings, err := manager.GetSettings(context.Background())
	if err != nil || settings.Spec.DefaultStorageClass != "ebs-ssd" {
		t.Fatalf("GetSettings() settings=%#v error=%v", settings, err)
	}
	settings.Spec.ExternalNodeAddress = "203.0.113.10"
	updated, err := manager.UpdateSettings(context.Background(), settings.Spec)
	if err != nil || updated.Spec.ExternalNodeAddress != "203.0.113.10" {
		t.Fatalf("UpdateSettings() settings=%#v error=%v", updated, err)
	}
	updated.Spec.ExternalNodeAddress = "203.0.113.11"
	updated, err = manager.UpdateSettings(context.Background(), updated.Spec)
	if err != nil || updated.Spec.ExternalNodeAddress != "203.0.113.11" {
		t.Fatalf("second UpdateSettings() settings=%#v error=%v", updated, err)
	}
	stored, err := manager.GetSettings(context.Background())
	if err != nil || stored.Spec.ExternalNodeAddress != "203.0.113.11" {
		t.Fatalf("stored settings=%#v error=%v", stored, err)
	}
	audits, err := manager.ListAuditEvents(context.Background(), 20)
	if err != nil ||
		len(audits) != 4 ||
		audits[0].Spec.Action != "settings.update" ||
		audits[2].Name != "newer" {
		t.Fatalf("ListAuditEvents() events=%#v error=%v", audits, err)
	}
	if audits[3].Spec.Summary["password"] != "[REDACTED]" ||
		audits[3].Spec.Summary["namespace"] != "team-a" {
		t.Fatalf("audit summary was not redacted: %#v", audits[3].Spec.Summary)
	}
	limited, err := manager.ListAuditEvents(context.Background(), 1)
	if err != nil || len(limited) != 1 {
		t.Fatalf("limited audit events=%#v error=%v", limited, err)
	}
}

func TestOperationsManagerDiscoversExistingKasmDeployments(t *testing.T) {
	deployment := platformDiscoveryDeployment()
	service := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "browser", Namespace: "team-a"},
		Spec: corev1.ServiceSpec{
			Selector: map[string]string{"app": "browser"},
		},
	}
	manager := newTestWorkspaceManager(newPlatformFakeClient(t, deployment, service), nil)

	results, err := manager.Discover(context.Background(), "team-a")
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}
	if len(results) != 1 || !results[0].Candidate || results[0].Service == nil {
		t.Fatalf("results = %#v", results)
	}
}

func TestOperationsManagerBuildsAndConfirmsAdoptionPlan(t *testing.T) {
	deployment := platformDiscoveryDeployment()
	deployment.Spec.Template.Spec.Containers[0].Env = []corev1.EnvVar{{
		Name:  "VNC_PW",
		Value: "legacy-vnc-value",
	}}
	manager := newTestWorkspaceManager(newPlatformFakeClient(t, deployment), nil)
	request := AdoptionRequest{
		Namespace:  "team-a",
		Deployment: "browser",
		TargetName: "browser",
	}

	plan, err := manager.AdoptionPlan(context.Background(), request)
	if err != nil {
		t.Fatalf("AdoptionPlan() error = %v", err)
	}
	if plan.Workspace == nil ||
		plan.Workspace.Spec.Adoption == nil ||
		len(plan.Resources) != 1 {
		t.Fatalf("plan = %#v", plan)
	}
	request.Confirm = true
	request.ExpectedState = append([]discovery.ResourceSnapshot(nil), plan.Resources...)
	confirmed, err := manager.AdoptionPlan(
		context.Background(),
		request,
	)
	if err != nil {
		t.Fatalf("confirmation error = %v", err)
	}
	if confirmed.Workspace == nil {
		t.Fatalf("confirmed plan = %#v", confirmed)
	}
	workspace := &kasmv1alpha1.KasmWorkspace{}
	if err := manager.Client.Get(
		context.Background(),
		client.ObjectKey{Namespace: "team-a", Name: "browser"},
		workspace,
	); err != nil {
		t.Fatalf("get adopted workspace: %v", err)
	}
	adoptedDeployment := &appsv1.Deployment{}
	if err := manager.Client.Get(
		context.Background(),
		client.ObjectKey{Namespace: "team-a", Name: "browser"},
		adoptedDeployment,
	); err != nil {
		t.Fatalf("get adopted Deployment: %v", err)
	}
	if adoptedDeployment.Labels["app.kubernetes.io/managed-by"] != "kasm-manager" ||
		len(adoptedDeployment.OwnerReferences) != 1 ||
		adoptedDeployment.Spec.Template.Spec.Containers[0].Env[0].ValueFrom == nil {
		t.Fatalf("adopted Deployment = %#v", adoptedDeployment)
	}
	secret := &corev1.Secret{}
	if err := manager.Client.Get(
		context.Background(),
		client.ObjectKey{Namespace: "team-a", Name: "browser-credentials"},
		secret,
	); err != nil {
		t.Fatalf("get adopted credentials: %v", err)
	}
	if string(secret.Data["VNC_PW"]) != "legacy-vnc-value" {
		t.Fatalf("credentials Secret data = %#v", secret.Data)
	}
}

func TestOperationsManagerRejectsStaleAdoptionPreview(t *testing.T) {
	deployment := platformDiscoveryDeployment()
	manager := newTestWorkspaceManager(newPlatformFakeClient(t, deployment), nil)
	request := AdoptionRequest{
		Namespace:  "team-a",
		Deployment: "browser",
		TargetName: "browser",
	}
	plan, err := manager.AdoptionPlan(context.Background(), request)
	if err != nil {
		t.Fatalf("preview error = %v", err)
	}
	expected := append([]discovery.ResourceSnapshot(nil), plan.Resources...)
	expected[0].ResourceVersion = "stale"
	request.Confirm = true
	request.ExpectedState = expected

	if _, err := manager.AdoptionPlan(
		context.Background(),
		request,
	); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale confirmation error = %v", err)
	}
}

func TestOperationsManagerConfirmsAdoptionWithExistingSecretServiceIngressAndPVC(t *testing.T) {
	deployment := platformDiscoveryDeployment()
	deployment.Spec.Template.Spec.Volumes = []corev1.Volume{{
		Name: "home",
		VolumeSource: corev1.VolumeSource{
			PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
				ClaimName: "browser-home",
			},
		},
	}}
	deployment.Spec.Template.Spec.Containers[0].Env = []corev1.EnvVar{{
		Name: "VNC_PW",
		ValueFrom: &corev1.EnvVarSource{
			SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: "existing-vnc"},
				Key:                  "VNC_PW",
			},
		},
	}}
	service := platformDiscoveryService()
	ingress := platformDiscoveryIngress()
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "existing-vnc",
			Namespace:       "team-a",
			UID:             types.UID("secret-uid"),
			ResourceVersion: "20",
		},
		Data: map[string][]byte{"VNC_PW": []byte("stored-vnc-value")},
	}
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "browser-home",
			Namespace:       "team-a",
			UID:             types.UID("pvc-uid"),
			ResourceVersion: "30",
		},
	}
	manager := newTestWorkspaceManager(
		newPlatformFakeClient(t, deployment, service, ingress, secret, pvc),
		nil,
	)
	request := AdoptionRequest{
		Namespace:  "team-a",
		Deployment: "browser",
		TargetName: "browser",
	}

	plan, err := manager.AdoptionPlan(context.Background(), request)
	if err != nil {
		t.Fatalf("AdoptionPlan() error = %v", err)
	}
	if plan.Workspace.Spec.Adoption.SourceServiceName != "browser" ||
		plan.Workspace.Spec.Adoption.SourceIngressName != "browser" ||
		plan.Workspace.Spec.Adoption.SourceSecretName != "existing-vnc" ||
		plan.Workspace.Spec.Storage.ExistingClaimName != "browser-home" ||
		len(plan.Resources) != 5 {
		t.Fatalf("plan = %#v", plan)
	}

	request.Confirm = true
	request.ExpectedState = append([]discovery.ResourceSnapshot(nil), plan.Resources...)
	if _, err := manager.AdoptionPlan(context.Background(), request); err != nil {
		t.Fatalf("confirmed adoption error = %v", err)
	}

	adoptedSecret := &corev1.Secret{}
	if err := manager.Client.Get(
		context.Background(),
		types.NamespacedName{Namespace: "team-a", Name: "existing-vnc"},
		adoptedSecret,
	); err != nil {
		t.Fatalf("get adopted Secret: %v", err)
	}
	if adoptedSecret.Labels["app.kubernetes.io/managed-by"] != "kasm-manager" ||
		adoptedSecret.Annotations[adoptedFromAnnotation] != "browser" ||
		len(adoptedSecret.OwnerReferences) != 1 {
		t.Fatalf("adopted Secret metadata = %#v", adoptedSecret.ObjectMeta)
	}
	generatedSecret := &corev1.Secret{}
	if err := manager.Client.Get(
		context.Background(),
		types.NamespacedName{Namespace: "team-a", Name: "browser-credentials"},
		generatedSecret,
	); !apierrors.IsNotFound(err) {
		t.Fatalf("generated Secret error = %v, want not found", err)
	}
	adoptedPVC := &corev1.PersistentVolumeClaim{}
	if err := manager.Client.Get(
		context.Background(),
		types.NamespacedName{Namespace: "team-a", Name: "browser-home"},
		adoptedPVC,
	); err != nil {
		t.Fatalf("get adopted PVC: %v", err)
	}
	if len(adoptedPVC.OwnerReferences) != 0 ||
		adoptedPVC.Labels["app.kubernetes.io/managed-by"] != "kasm-manager" {
		t.Fatalf("adopted PVC should be labeled but not owned: %#v", adoptedPVC.ObjectMeta)
	}
}

func TestOperationsManagerGeneratesCredentialsWhenAdoptedDeploymentHasNoVNCSecret(t *testing.T) {
	deployment := platformDiscoveryDeployment()
	deployment.Spec.Template.Spec.ImagePullSecrets = []corev1.LocalObjectReference{
		{Name: "pull-secret"},
	}
	pullSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "pull-secret", Namespace: "team-a"},
		Data:       map[string][]byte{".dockerconfigjson": []byte("{}")},
	}
	manager := newTestWorkspaceManager(newPlatformFakeClient(t, deployment, pullSecret), nil)
	request := AdoptionRequest{
		Namespace:  "team-a",
		Deployment: "browser",
		TargetName: "browser",
	}
	plan, err := manager.AdoptionPlan(context.Background(), request)
	if err != nil {
		t.Fatalf("AdoptionPlan() error = %v", err)
	}
	request.Confirm = true
	request.ExpectedState = append([]discovery.ResourceSnapshot(nil), plan.Resources...)

	if _, err := manager.AdoptionPlan(context.Background(), request); err != nil {
		t.Fatalf("confirmed adoption error = %v", err)
	}

	adoptedDeployment := &appsv1.Deployment{}
	if err := manager.Client.Get(
		context.Background(),
		types.NamespacedName{Namespace: "team-a", Name: "browser"},
		adoptedDeployment,
	); err != nil {
		t.Fatalf("get adopted Deployment: %v", err)
	}
	environment := adoptedDeployment.Spec.Template.Spec.Containers[0].Env
	if len(environment) != 1 ||
		environment[0].Name != "VNC_PW" ||
		environment[0].ValueFrom == nil ||
		environment[0].ValueFrom.SecretKeyRef.Name != "browser-credentials" {
		t.Fatalf("adopted Deployment environment = %#v", environment)
	}
	secret := &corev1.Secret{}
	if err := manager.Client.Get(
		context.Background(),
		types.NamespacedName{Namespace: "team-a", Name: "browser-credentials"},
		secret,
	); err != nil {
		t.Fatalf("get generated Secret: %v", err)
	}
	if string(secret.Data["VNC_PW"]) != "new-random-password" ||
		len(secret.OwnerReferences) != 1 {
		t.Fatalf("generated Secret = %#v", secret)
	}
}

func TestOperationsManagerRejectsAdoptionConfirmationWithDifferentTargetName(t *testing.T) {
	deployment := platformDiscoveryDeployment()
	manager := newTestWorkspaceManager(newPlatformFakeClient(t, deployment), nil)
	request := AdoptionRequest{
		Namespace:  "team-a",
		Deployment: "browser",
		TargetName: "browser-copy",
	}
	plan, err := manager.AdoptionPlan(context.Background(), request)
	if err != nil {
		t.Fatalf("AdoptionPlan() error = %v", err)
	}
	request.Confirm = true
	request.ExpectedState = append([]discovery.ResourceSnapshot(nil), plan.Resources...)

	if _, err := manager.AdoptionPlan(context.Background(), request); !errors.Is(err, ErrInvalid) {
		t.Fatalf("target mismatch error = %v", err)
	}
}

func TestOperationsManagerReportsMissingAdoptionDependenciesAsBlockers(t *testing.T) {
	deployment := platformDiscoveryDeployment()
	deployment.Spec.Template.Spec.Volumes = []corev1.Volume{{
		Name: "home",
		VolumeSource: corev1.VolumeSource{
			PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
				ClaimName: "missing-home",
			},
		},
	}}
	deployment.Spec.Template.Spec.Containers[0].EnvFrom = []corev1.EnvFromSource{{
		SecretRef: &corev1.SecretEnvSource{
			LocalObjectReference: corev1.LocalObjectReference{Name: "missing-secret"},
		},
	}}
	manager := newTestWorkspaceManager(newPlatformFakeClient(t, deployment), nil)
	request := AdoptionRequest{
		Namespace:  "team-a",
		Deployment: "browser",
		TargetName: "browser",
	}

	plan, err := manager.AdoptionPlan(context.Background(), request)
	if err != nil {
		t.Fatalf("AdoptionPlan() error = %v", err)
	}
	if len(plan.Blockers) != 2 {
		t.Fatalf("blockers = %#v", plan.Blockers)
	}
	request.Confirm = true
	request.ExpectedState = append([]discovery.ResourceSnapshot(nil), plan.Resources...)
	if _, err := manager.AdoptionPlan(context.Background(), request); !errors.Is(err, ErrInvalid) {
		t.Fatalf("confirmation error = %v", err)
	}
}

func TestOperationsManagerRejectsInvalidTemplateSettingsAndVolumeSize(t *testing.T) {
	manager := newTestWorkspaceManager(newPlatformFakeClient(t), nil)
	if _, err := manager.CreateTemplate(
		context.Background(),
		TemplateRequest{},
	); !errors.Is(err, ErrInvalid) {
		t.Fatalf("template validation error = %v", err)
	}
	if _, err := manager.UpdateSettings(
		context.Background(),
		kasmv1alpha1.KasmClusterConfigSpec{
			NodePortMin:     32767,
			NodePortMax:     30000,
			DefaultDiskSize: resource.MustParse("20Gi"),
			DefaultShmSize:  resource.MustParse("1Gi"),
		},
	); !errors.Is(err, ErrInvalid) {
		t.Fatalf("settings validation error = %v", err)
	}
	if _, err := manager.ResizeVolume(
		context.Background(),
		"team-a",
		"missing",
		resource.Quantity{},
	); !errors.Is(err, ErrInvalid) {
		t.Fatalf("volume validation error = %v", err)
	}
}

func platformDiscoveryService() *corev1.Service {
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "browser",
			Namespace:       "team-a",
			UID:             types.UID("service-uid"),
			ResourceVersion: "40",
		},
		Spec: corev1.ServiceSpec{
			Selector: map[string]string{"app": "browser"},
			Ports: []corev1.ServicePort{{
				Name:       "http",
				Port:       6901,
				TargetPort: intstr.FromInt32(6901),
			}},
		},
	}
}

func platformDiscoveryIngress() *networkingv1.Ingress {
	pathType := networkingv1.PathTypePrefix
	return &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "browser",
			Namespace:       "team-a",
			UID:             types.UID("ingress-uid"),
			ResourceVersion: "50",
		},
		Spec: networkingv1.IngressSpec{
			Rules: []networkingv1.IngressRule{{
				Host: "browser.example.test",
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
}

func platformDiscoveryDeployment() *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "browser",
			Namespace:       "team-a",
			UID:             types.UID("deployment-uid"),
			ResourceVersion: "10",
		},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "browser"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "browser"}},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Name:  "kasm",
						Image: "kasmweb/chromium:1.0",
						Ports: []corev1.ContainerPort{{ContainerPort: 6901}},
					}},
				},
			},
		},
	}
}
