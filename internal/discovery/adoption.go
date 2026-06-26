package discovery

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

type ResourceSnapshot struct {
	APIVersion      string    `json:"apiVersion"`
	Kind            string    `json:"kind"`
	Namespace       string    `json:"namespace,omitempty"`
	Name            string    `json:"name"`
	UID             types.UID `json:"uid"`
	ResourceVersion string    `json:"resourceVersion"`
}

type AdoptionPlan struct {
	Workspace       *kasmv1alpha1.KasmWorkspace `json:"workspace,omitempty"`
	Resources       []ResourceSnapshot          `json:"resources,omitempty"`
	PreservedFields []string                    `json:"preservedFields,omitempty"`
	Conflicts       []string                    `json:"conflicts,omitempty"`
	Blockers        []string                    `json:"blockers,omitempty"`
}

func BuildAdoptionPlan(result ScanResult, targetName string) AdoptionPlan {
	plan := AdoptionPlan{}
	if !result.Candidate || result.Deployment == nil {
		reason := result.ReadOnlyReason
		if reason == "" {
			reason = "deployment is not a Kasm discovery candidate"
		}
		plan.Blockers = []string{reason}
		return plan
	}
	if targetName == "" {
		plan.Blockers = []string{"target workspace name is required"}
		return plan
	}
	plan.Blockers = append(plan.Blockers, adoptionBlockers(result)...)
	if len(plan.Blockers) > 0 {
		return plan
	}

	container := selectedContainer(result)
	if container == nil {
		plan.Blockers = []string{"deployment has no container to adopt"}
		return plan
	}
	workspace := &kasmv1alpha1.KasmWorkspace{
		TypeMeta: metav1.TypeMeta{
			APIVersion: kasmv1alpha1.GroupVersion.String(),
			Kind:       "KasmWorkspace",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      targetName,
			Namespace: result.Deployment.Namespace,
		},
		Spec: kasmv1alpha1.KasmWorkspaceSpec{
			Image: kasmv1alpha1.ImageSpec{
				Repository: container.Image,
				PullPolicy: container.ImagePullPolicy,
			},
			Resources:  resourcesFrom(container.Resources),
			Env:        safeEnvironment(container.Env),
			Access:     accessFrom(result),
			HealthMode: kasmv1alpha1.HealthModeCompatible,
			Adoption: &kasmv1alpha1.WorkspaceAdoption{
				Mode:                 "ImportCurrent",
				SourceDeploymentName: result.Deployment.Name,
			},
		},
	}
	if result.Service != nil {
		workspace.Spec.Adoption.SourceServiceName = result.Service.Name
	}
	if result.Ingress != nil {
		workspace.Spec.Adoption.SourceIngressName = result.Ingress.Name
	}
	if len(result.PersistentVolumeClaims) > 0 {
		workspace.Spec.Storage.Enabled = true
		workspace.Spec.Storage.ExistingClaimName = result.PersistentVolumeClaims[0]
	}
	workspace.ApplyDefaults()
	plan.Workspace = workspace
	plan.Resources = resourceSnapshots(result)
	plan.PreservedFields = []string{
		"deployment.spec.template.spec",
		"service.spec.clusterIP",
		"service.spec.nodePort",
		"persistentVolumeClaim",
	}
	return plan
}

func adoptionBlockers(result ScanResult) []string {
	var blockers []string
	if hasControllerOwner(result.Deployment.OwnerReferences) {
		blockers = append(blockers, "Deployment already has a controlling owner")
	}
	if len(result.Deployment.Spec.Template.Spec.Containers) != 1 {
		blockers = append(blockers, "Deployment must contain exactly one application container")
	}
	if result.Deployment.Spec.Template.Spec.HostNetwork ||
		result.Deployment.Spec.Template.Spec.HostPID ||
		result.Deployment.Spec.Template.Spec.HostIPC {
		blockers = append(blockers, "host namespace workloads cannot be adopted")
	}
	if result.Service != nil && hasControllerOwner(result.Service.OwnerReferences) {
		blockers = append(blockers, "Service already has a controlling owner")
	}
	if result.Ingress != nil && hasControllerOwner(result.Ingress.OwnerReferences) {
		blockers = append(blockers, "Ingress already has a controlling owner")
	}
	return blockers
}

func hasControllerOwner(references []metav1.OwnerReference) bool {
	for _, reference := range references {
		if reference.Controller != nil && *reference.Controller {
			return true
		}
	}
	return false
}

func selectedContainer(result ScanResult) *corev1.Container {
	if result.Deployment == nil {
		return nil
	}
	for index := range result.Deployment.Spec.Template.Spec.Containers {
		container := &result.Deployment.Spec.Template.Spec.Containers[index]
		if container.Name == result.ContainerName {
			return container
		}
	}
	if len(result.Deployment.Spec.Template.Spec.Containers) > 0 {
		return &result.Deployment.Spec.Template.Spec.Containers[0]
	}
	return nil
}

func resourcesFrom(requirements corev1.ResourceRequirements) kasmv1alpha1.WorkspaceResources {
	return kasmv1alpha1.WorkspaceResources{
		CPURequest:    requirements.Requests[corev1.ResourceCPU].DeepCopy(),
		CPULimit:      requirements.Limits[corev1.ResourceCPU].DeepCopy(),
		MemoryRequest: requirements.Requests[corev1.ResourceMemory].DeepCopy(),
		MemoryLimit:   requirements.Limits[corev1.ResourceMemory].DeepCopy(),
	}
}

func safeEnvironment(environment []corev1.EnvVar) []corev1.EnvVar {
	filtered := make([]corev1.EnvVar, 0, len(environment))
	for _, variable := range environment {
		if sensitiveEnvironmentName(variable.Name) {
			continue
		}
		switch variable.Name {
		case "VNC_PW", "HOME", "DISPLAY", "KASM_PORT":
			continue
		default:
			filtered = append(filtered, *variable.DeepCopy())
		}
	}
	return filtered
}

func accessFrom(result ScanResult) kasmv1alpha1.WorkspaceAccess {
	if result.Ingress != nil && len(result.Ingress.Spec.Rules) > 0 {
		access := kasmv1alpha1.WorkspaceAccess{
			Type:     kasmv1alpha1.AccessTypeIngress,
			Port:     result.Port,
			Hostname: result.Ingress.Spec.Rules[0].Host,
		}
		if result.Ingress.Spec.IngressClassName != nil {
			access.IngressClassName = *result.Ingress.Spec.IngressClassName
		}
		if len(result.Ingress.Spec.TLS) > 0 {
			access.TLSSecretName = result.Ingress.Spec.TLS[0].SecretName
		}
		return access
	}
	access := kasmv1alpha1.WorkspaceAccess{
		Type: kasmv1alpha1.AccessTypeNodePort,
		Port: result.Port,
	}
	if result.Service != nil && len(result.Service.Spec.Ports) > 0 {
		access.NodePort = result.Service.Spec.Ports[0].NodePort
	}
	return access
}

func resourceSnapshots(result ScanResult) []ResourceSnapshot {
	snapshots := []ResourceSnapshot{snapshot(
		"apps/v1",
		"Deployment",
		result.Deployment.Namespace,
		result.Deployment.Name,
		result.Deployment.UID,
		result.Deployment.ResourceVersion,
	)}
	if result.Service != nil {
		snapshots = append(snapshots, snapshot(
			"v1",
			"Service",
			result.Service.Namespace,
			result.Service.Name,
			result.Service.UID,
			result.Service.ResourceVersion,
		))
	}
	if result.Ingress != nil {
		snapshots = append(snapshots, snapshot(
			"networking.k8s.io/v1",
			"Ingress",
			result.Ingress.Namespace,
			result.Ingress.Name,
			result.Ingress.UID,
			result.Ingress.ResourceVersion,
		))
	}
	return snapshots
}

func snapshot(
	apiVersion string,
	kind string,
	namespace string,
	name string,
	uid types.UID,
	resourceVersion string,
) ResourceSnapshot {
	return ResourceSnapshot{
		APIVersion:      apiVersion,
		Kind:            kind,
		Namespace:       namespace,
		Name:            name,
		UID:             uid,
		ResourceVersion: resourceVersion,
	}
}
