package controller

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/types"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

func isImportedWorkspace(workspace *kasmv1alpha1.KasmWorkspace) bool {
	return workspace.Spec.Adoption != nil &&
		workspace.Spec.Adoption.Mode == "ImportCurrent"
}

func (r *KasmWorkspaceReconciler) ensureImportedDeployment(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	name := workspace.Spec.Adoption.SourceDeploymentName
	if name == "" {
		return fmt.Errorf("imported workspace source Deployment is required")
	}
	deployment := &appsv1.Deployment{}
	if err := r.Get(ctx, types.NamespacedName{
		Namespace: workspace.Namespace,
		Name:      name,
	}, deployment); err != nil {
		return err
	}
	if err := requireManaged(deployment, workspace); err != nil {
		return err
	}
	updated := deployment.DeepCopy()
	replicas := int32(1)
	if workspace.Spec.DesiredState == kasmv1alpha1.DesiredStateStopped {
		replicas = 0
	}
	changed := updated.Spec.Replicas == nil || *updated.Spec.Replicas != replicas
	if changed {
		updated.Spec.Replicas = &replicas
	}
	if restartedAt := workspace.Annotations[kasmv1alpha1.RestartedAtAnnotation]; restartedAt != "" {
		if updated.Spec.Template.Annotations[kasmv1alpha1.RestartedAtAnnotation] != restartedAt {
			annotations := cloneStringMap(updated.Spec.Template.Annotations)
			annotations[kasmv1alpha1.RestartedAtAnnotation] = restartedAt
			updated.Spec.Template.Annotations = annotations
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if err := r.Update(ctx, updated); err != nil {
		return fmt.Errorf("update imported Deployment lifecycle: %w", err)
	}
	return nil
}

func (r *KasmWorkspaceReconciler) ensureImportedService(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	name := workspace.Spec.Adoption.SourceServiceName
	if name == "" {
		return nil
	}
	service := &corev1.Service{}
	if err := r.Get(ctx, types.NamespacedName{
		Namespace: workspace.Namespace,
		Name:      name,
	}, service); err != nil {
		return err
	}
	return requireManaged(service, workspace)
}

func (r *KasmWorkspaceReconciler) ensureImportedIngress(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	name := workspace.Spec.Adoption.SourceIngressName
	if name == "" {
		return nil
	}
	ingress := &networkingv1.Ingress{}
	if err := r.Get(ctx, types.NamespacedName{
		Namespace: workspace.Namespace,
		Name:      name,
	}, ingress); err != nil {
		return err
	}
	return requireManaged(ingress, workspace)
}

func importedCredentialSecretName(workspace *kasmv1alpha1.KasmWorkspace) string {
	if isImportedWorkspace(workspace) &&
		workspace.Spec.Adoption.SourceSecretName != "" {
		return workspace.Spec.Adoption.SourceSecretName
	}
	return ""
}

func cloneStringMap(source map[string]string) map[string]string {
	cloned := make(map[string]string, len(source)+1)
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}
