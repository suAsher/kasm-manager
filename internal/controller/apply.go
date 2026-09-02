package controller

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/builders"
	"wellspiking.ai/platform/kasm-manager/internal/security"
)

func (r *KasmWorkspaceReconciler) ensureCredentials(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	if sourceName := importedCredentialSecretName(workspace); sourceName != "" {
		secret := &corev1.Secret{}
		if err := r.Get(ctx, types.NamespacedName{
			Namespace: workspace.Namespace,
			Name:      sourceName,
		}, secret); err != nil {
			return err
		}
		return requireManaged(secret, workspace)
	}
	key := types.NamespacedName{
		Namespace: workspace.Namespace,
		Name:      builders.CredentialsSecretName(workspace),
	}
	existing := &corev1.Secret{}
	if err := r.Get(ctx, key, existing); err == nil {
		return requireManaged(existing, workspace)
	} else if !apierrors.IsNotFound(err) {
		return err
	}

	password, err := security.GenerateVNCPassphrase()
	if err != nil {
		return err
	}
	if err := r.Create(ctx, builders.BuildSecret(workspace, password)); err != nil {
		return fmt.Errorf("create credentials Secret: %w", err)
	}
	return nil
}

// ensureBrowserPolicy keeps the workspace's Chromium policy in step with its
// spec, and removes it when the restriction is lifted — a stale ConfigMap would
// keep restricting whichever desktop still mounts it.
func (r *KasmWorkspaceReconciler) ensureBrowserPolicy(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	desired := builders.BuildBrowserPolicy(workspace)
	if desired == nil {
		existing := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:      builders.BrowserPolicyConfigMapName(workspace.Name),
				Namespace: workspace.Namespace,
			},
		}
		if err := r.Client.Delete(ctx, existing); err != nil {
			return client.IgnoreNotFound(err)
		}
		return nil
	}
	existing := &corev1.ConfigMap{ObjectMeta: desired.ObjectMeta}
	_, err := controllerutil.CreateOrPatch(ctx, r.Client, existing, func() error {
		if existing.CreationTimestamp.IsZero() {
			existing.Labels = desired.Labels
			existing.OwnerReferences = desired.OwnerReferences
		} else if err := requireManaged(existing, workspace); err != nil {
			return err
		}
		existing.Data = desired.Data
		return nil
	})
	return err
}

func (r *KasmWorkspaceReconciler) ensurePVC(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	desired := builders.BuildPVC(workspace)
	if desired == nil {
		return nil
	}

	existing := &corev1.PersistentVolumeClaim{}
	key := client.ObjectKeyFromObject(desired)
	if err := r.Get(ctx, key, existing); err == nil {
		if err := requireManaged(existing, workspace); err != nil {
			return err
		}
		current := existing.Spec.Resources.Requests[corev1.ResourceStorage]
		requested := desired.Spec.Resources.Requests[corev1.ResourceStorage]
		if err := kasmv1alpha1.ValidateStorageResize(current, requested); err != nil {
			return err
		}
		if requested.Cmp(current) > 0 {
			before := existing.DeepCopy()
			existing.Spec.Resources.Requests[corev1.ResourceStorage] = requested
			if err := r.Patch(ctx, existing, client.MergeFrom(before)); err != nil {
				return fmt.Errorf("expand PersistentVolumeClaim: %w", err)
			}
		}
		return nil
	} else if !apierrors.IsNotFound(err) {
		return err
	}

	if err := r.Create(ctx, desired); err != nil {
		return fmt.Errorf("create PersistentVolumeClaim: %w", err)
	}
	return nil
}

func (r *KasmWorkspaceReconciler) ensureDeployment(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	if isImportedWorkspace(workspace) {
		return r.ensureImportedDeployment(ctx, workspace)
	}
	config, err := r.clusterConfig(ctx)
	if err != nil {
		return err
	}
	desired := builders.BuildDeploymentWithOptions(
		workspace,
		builders.CredentialsSecretName(workspace),
		claimNameFor(workspace),
		builders.DeploymentOptions{
			PermissionImage: r.PermissionInitImage,
			SharedGPU:       config.Spec.SharedGPU,
			Session:         config.Spec.Session,
		},
	)
	existing := &appsv1.Deployment{
		ObjectMeta: desired.ObjectMeta,
	}
	if _, err := controllerutil.CreateOrPatch(ctx, r.Client, existing, func() error {
		if existing.CreationTimestamp.IsZero() {
			existing.Labels = desired.Labels
			existing.OwnerReferences = desired.OwnerReferences
		} else if err := requireManaged(existing, workspace); err != nil {
			return err
		}
		existing.Spec = *desired.Spec.DeepCopy()
		return nil
	}); err != nil {
		return fmt.Errorf("apply Deployment: %w", err)
	}
	return nil
}

func (r *KasmWorkspaceReconciler) ensureService(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	if isImportedWorkspace(workspace) &&
		workspace.Spec.Adoption.SourceServiceName != "" {
		return r.ensureImportedService(ctx, workspace)
	}
	desired := builders.BuildService(workspace)
	existing := &corev1.Service{
		ObjectMeta: desired.ObjectMeta,
	}
	_, err := controllerutil.CreateOrPatch(ctx, r.Client, existing, func() error {
		if existing.CreationTimestamp.IsZero() {
			existing.Labels = desired.Labels
			existing.OwnerReferences = desired.OwnerReferences
		} else if err := requireManaged(existing, workspace); err != nil {
			return err
		}

		clusterIP := existing.Spec.ClusterIP
		clusterIPs := append([]string(nil), existing.Spec.ClusterIPs...)
		ipFamilies := append([]corev1.IPFamily(nil), existing.Spec.IPFamilies...)
		ipFamilyPolicy := existing.Spec.IPFamilyPolicy
		allocatedNodePort := int32(0)
		if len(existing.Spec.Ports) > 0 {
			allocatedNodePort = existing.Spec.Ports[0].NodePort
		}

		existing.Spec = *desired.Spec.DeepCopy()
		existing.Spec.ClusterIP = clusterIP
		existing.Spec.ClusterIPs = clusterIPs
		existing.Spec.IPFamilies = ipFamilies
		existing.Spec.IPFamilyPolicy = ipFamilyPolicy
		// Keep a previously allocated node port stable, but never carry one
		// over onto a ClusterIP Service: the API server rejects that, which
		// would otherwise block migrating a workspace from NodePort to Portal.
		if existing.Spec.Type == corev1.ServiceTypeClusterIP {
			existing.Spec.Ports[0].NodePort = 0
		} else if existing.Spec.Ports[0].NodePort == 0 {
			existing.Spec.Ports[0].NodePort = allocatedNodePort
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("apply Service: %w", err)
	}
	return nil
}

func (r *KasmWorkspaceReconciler) ensureIngress(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	if isImportedWorkspace(workspace) &&
		workspace.Spec.Adoption.SourceIngressName != "" {
		return r.ensureImportedIngress(ctx, workspace)
	}
	desired := builders.BuildIngress(workspace, workspace.Name)
	key := types.NamespacedName{Namespace: workspace.Namespace, Name: workspace.Name}
	if desired == nil {
		existing := &networkingv1.Ingress{}
		if err := r.Get(ctx, key, existing); err != nil {
			return client.IgnoreNotFound(err)
		}
		if !isManagedByWorkspace(existing, workspace) {
			return nil
		}
		return client.IgnoreNotFound(r.Delete(ctx, existing))
	}

	existing := &networkingv1.Ingress{
		ObjectMeta: desired.ObjectMeta,
	}
	_, err := controllerutil.CreateOrPatch(ctx, r.Client, existing, func() error {
		if existing.CreationTimestamp.IsZero() {
			existing.Labels = desired.Labels
			existing.OwnerReferences = desired.OwnerReferences
		} else if err := requireManaged(existing, workspace); err != nil {
			return err
		}
		existing.Annotations = desired.Annotations
		existing.Spec = *desired.Spec.DeepCopy()
		return nil
	})
	if err != nil {
		return fmt.Errorf("apply Ingress: %w", err)
	}
	return nil
}

func requireManaged(
	object client.Object,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	if isManagedByWorkspace(object, workspace) {
		return nil
	}
	return fmt.Errorf(
		"%T %s/%s is not managed by kasm-manager",
		object,
		object.GetNamespace(),
		object.GetName(),
	)
}

func isManagedByWorkspace(
	object client.Object,
	workspace *kasmv1alpha1.KasmWorkspace,
) bool {
	for _, reference := range object.GetOwnerReferences() {
		if reference.UID == workspace.UID &&
			reference.Kind == "KasmWorkspace" &&
			reference.Name == workspace.Name {
			return true
		}
	}
	labels := object.GetLabels()
	return labels[builders.ManagedByLabel] == builders.ManagedByValue &&
		labels[builders.WorkspaceLabel] == workspace.Name
}

func claimNameFor(workspace *kasmv1alpha1.KasmWorkspace) string {
	if !workspace.Spec.Storage.Enabled {
		return ""
	}
	return builders.DataClaimName(workspace)
}
