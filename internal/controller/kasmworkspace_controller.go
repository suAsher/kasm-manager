/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/builders"
)

const workspaceFinalizer = "kasm.wellspiking.ai/workspace-protection"

// KasmWorkspaceReconciler reconciles a KasmWorkspace object.
type KasmWorkspaceReconciler struct {
	client.Client
	Scheme              *runtime.Scheme
	PermissionInitImage string
}

// +kubebuilder:rbac:groups=kasm.wellspiking.ai,resources=kasmworkspaces,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=kasm.wellspiking.ai,resources=kasmworkspaces/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=kasm.wellspiking.ai,resources=kasmworkspaces/finalizers,verbs=update
// +kubebuilder:rbac:groups=kasm.wellspiking.ai,resources=kasmimagetemplates;kasmclusterconfigs,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=kasm.wellspiking.ai,resources=kasmauditevents,verbs=get;list;watch;create
// +kubebuilder:rbac:groups="",resources=secrets;services;persistentvolumeclaims;configmaps,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=namespaces,verbs=get;list;watch;create
// +kubebuilder:rbac:groups="",resources=pods;events;nodes,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=pods/log,verbs=get
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=networking.k8s.io,resources=ingresses,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=networking.k8s.io,resources=ingressclasses,verbs=get;list;watch
// +kubebuilder:rbac:groups=storage.k8s.io,resources=storageclasses,verbs=get;list;watch
// +kubebuilder:rbac:groups=node.k8s.io,resources=runtimeclasses,verbs=get;list;watch

func (r *KasmWorkspaceReconciler) Reconcile(
	ctx context.Context,
	req ctrl.Request,
) (ctrl.Result, error) {
	log := logf.FromContext(ctx).WithValues(
		"workspace", req.Name,
		"namespace", req.Namespace,
	)

	workspace := &kasmv1alpha1.KasmWorkspace{}
	if err := r.Get(ctx, req.NamespacedName, workspace); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	if !workspace.DeletionTimestamp.IsZero() {
		if containsString(workspace.Finalizers, workspaceFinalizer) {
			if err := r.cleanupRuntimeResources(ctx, workspace); err != nil {
				return ctrl.Result{}, err
			}
			before := workspace.DeepCopy()
			workspace.Finalizers = removeString(workspace.Finalizers, workspaceFinalizer)
			if err := r.Patch(ctx, workspace, client.MergeFrom(before)); err != nil {
				return ctrl.Result{}, fmt.Errorf("remove workspace finalizer: %w", err)
			}
		}
		return ctrl.Result{}, nil
	}

	workspace.ApplyDefaults()
	if err := kasmv1alpha1.ValidateWorkspace(workspace, kasmv1alpha1.DefaultLimits()); err != nil {
		if statusErr := r.patchFailedStatus(ctx, workspace, "InvalidSpec", err); statusErr != nil {
			return ctrl.Result{}, statusErr
		}
		return ctrl.Result{}, err
	}

	if !containsString(workspace.Finalizers, workspaceFinalizer) {
		before := workspace.DeepCopy()
		workspace.Finalizers = append(workspace.Finalizers, workspaceFinalizer)
		if err := r.Patch(ctx, workspace, client.MergeFrom(before)); err != nil {
			return ctrl.Result{}, fmt.Errorf("add workspace finalizer: %w", err)
		}
	}

	if err := r.ensureCredentials(ctx, workspace); err != nil {
		return ctrl.Result{}, err
	}
	if err := r.ensurePVC(ctx, workspace); err != nil {
		return ctrl.Result{}, err
	}
	if err := r.ensureBrowserPolicy(ctx, workspace); err != nil {
		return ctrl.Result{}, err
	}
	if err := r.ensureDeployment(ctx, workspace); err != nil {
		return ctrl.Result{}, err
	}
	if err := r.ensureService(ctx, workspace); err != nil {
		return ctrl.Result{}, err
	}
	if err := r.ensureIngress(ctx, workspace); err != nil {
		return ctrl.Result{}, err
	}
	if err := r.patchWorkspaceStatus(ctx, workspace); err != nil {
		return ctrl.Result{}, err
	}

	log.Info("Reconciled KasmWorkspace")
	return ctrl.Result{}, nil
}

func (r *KasmWorkspaceReconciler) SetupWithManager(manager ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(manager).
		For(&kasmv1alpha1.KasmWorkspace{}, builder.WithPredicates()).
		Owns(&corev1.Secret{}).
		Owns(&appsv1.Deployment{}).
		Owns(&corev1.Service{}).
		Owns(&networkingv1.Ingress{}).
		// Pods are owned by the ReplicaSet, not by the workspace, so Owns()
		// does not reach them. Without this watch a pod becoming ready — or a
		// terminating pod finally going away — produces no reconcile, and the
		// status the console shows stays frozen at whatever it was mid-rollout.
		Watches(
			&corev1.Pod{},
			handler.EnqueueRequestsFromMapFunc(workspaceRequestFromLabels),
		).
		Watches(
			&corev1.PersistentVolumeClaim{},
			handler.EnqueueRequestsFromMapFunc(workspaceRequestFromLabels),
		).
		Named("kasmworkspace").
		Complete(r)
}

func (r *KasmWorkspaceReconciler) cleanupRuntimeResources(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	objects := []struct {
		object client.Object
		name   string
	}{
		{object: &networkingv1.Ingress{}, name: workspace.Name},
		{object: &corev1.Service{}, name: workspace.Name},
		{object: &appsv1.Deployment{}, name: workspace.Name},
		{object: &corev1.Secret{}, name: builders.CredentialsSecretName(workspace)},
	}
	if isImportedWorkspace(workspace) {
		objects[0].name = workspace.Spec.Adoption.SourceIngressName
		objects[1].name = workspace.Spec.Adoption.SourceServiceName
		objects[2].name = workspace.Spec.Adoption.SourceDeploymentName
		objects[3].name = workspace.Spec.Adoption.SourceSecretName
	}
	for _, candidate := range objects {
		if candidate.name == "" {
			continue
		}
		key := types.NamespacedName{
			Namespace: workspace.Namespace,
			Name:      candidate.name,
		}
		if err := r.Get(ctx, key, candidate.object); err != nil {
			if apierrors.IsNotFound(err) {
				continue
			}
			return err
		}
		if !isManagedByWorkspace(candidate.object, workspace) {
			continue
		}
		if err := r.Delete(ctx, candidate.object); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("delete %T %s: %w", candidate.object, key.Name, err)
		}
	}
	return nil
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func removeString(values []string, target string) []string {
	filtered := make([]string, 0, len(values))
	for _, value := range values {
		if value != target {
			filtered = append(filtered, value)
		}
	}
	return filtered
}

// workspaceRequestFromLabels maps a managed object back to the workspace that
// owns it, for the kinds Kubernetes does not give us an owner reference to.
func workspaceRequestFromLabels(
	_ context.Context,
	object client.Object,
) []reconcile.Request {
	if object.GetLabels()[builders.ManagedByLabel] != builders.ManagedByValue {
		return nil
	}
	name := object.GetLabels()[builders.WorkspaceLabel]
	if name == "" {
		return nil
	}
	return []reconcile.Request{{
		NamespacedName: types.NamespacedName{
			Namespace: object.GetNamespace(),
			Name:      name,
		},
	}}
}
