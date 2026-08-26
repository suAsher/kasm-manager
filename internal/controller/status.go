package controller

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/builders"
)

func (r *KasmWorkspaceReconciler) patchWorkspaceStatus(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	before := workspace.DeepCopy()
	status, err := r.projectWorkspaceStatus(ctx, workspace)
	if err != nil {
		return err
	}
	workspace.Status = status
	if err := r.Status().Patch(ctx, workspace, client.MergeFrom(before)); err != nil {
		return fmt.Errorf("patch workspace status: %w", err)
	}
	return nil
}

func (r *KasmWorkspaceReconciler) patchFailedStatus(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
	reason string,
	cause error,
) error {
	before := workspace.DeepCopy()
	workspace.Status.Phase = kasmv1alpha1.WorkspacePhaseFailed
	workspace.Status.ObservedGeneration = workspace.Generation
	workspace.Status.LastError = cause.Error()
	meta.SetStatusCondition(&workspace.Status.Conditions, metav1.Condition{
		Type:               "Ready",
		Status:             metav1.ConditionFalse,
		ObservedGeneration: workspace.Generation,
		Reason:             reason,
		Message:            cause.Error(),
	})
	if err := r.Status().Patch(ctx, workspace, client.MergeFrom(before)); err != nil {
		return fmt.Errorf("patch failed workspace status: %w", err)
	}
	return nil
}

func (r *KasmWorkspaceReconciler) projectWorkspaceStatus(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) (kasmv1alpha1.KasmWorkspaceStatus, error) {
	status := workspace.Status
	status.ObservedGeneration = workspace.Generation
	status.LastError = ""
	status.URL = ""
	status.NodePort = 0
	status.PodName = ""
	status.NodeName = ""
	status.RestartCount = 0

	if workspace.Spec.DesiredState == kasmv1alpha1.DesiredStateStopped {
		status.Phase = kasmv1alpha1.WorkspacePhaseStopped
		meta.SetStatusCondition(&status.Conditions, metav1.Condition{
			Type:               "Ready",
			Status:             metav1.ConditionFalse,
			ObservedGeneration: workspace.Generation,
			Reason:             "Stopped",
			Message:            "Workspace is stopped",
		})
		return status, nil
	}

	status.Phase = kasmv1alpha1.WorkspacePhaseCreating
	deployment := &appsv1.Deployment{}
	key := types.NamespacedName{Namespace: workspace.Namespace, Name: workspace.Name}
	if err := r.Get(ctx, key, deployment); err != nil && !apierrors.IsNotFound(err) {
		return status, err
	}

	service := &corev1.Service{}
	serviceKey := key
	if isImportedWorkspace(workspace) &&
		workspace.Spec.Adoption.SourceServiceName != "" {
		serviceKey.Name = workspace.Spec.Adoption.SourceServiceName
	}
	if err := r.Get(ctx, serviceKey, service); err == nil {
		if len(service.Spec.Ports) > 0 {
			status.NodePort = service.Spec.Ports[0].NodePort
		}
		switch workspace.Spec.Access.Type {
		case kasmv1alpha1.AccessTypeNodePort:
			if status.NodePort != 0 {
				externalNodeAddress, err := r.externalNodeAddress(ctx)
				if err != nil {
					return status, err
				}
				status.URL = httpsURL(externalNodeAddress, status.NodePort)
			}
		case kasmv1alpha1.AccessTypeLoadBalancer:
			status.URL = httpsURL(loadBalancerHost(service), workspace.Spec.Access.Port)
		}
	}
	switch workspace.Spec.Access.Type {
	case kasmv1alpha1.AccessTypeIngress:
		status.URL = "https://" + workspace.Spec.Access.Hostname
	case kasmv1alpha1.AccessTypePortal:
		config, err := r.clusterConfig(ctx)
		if err != nil {
			return status, err
		}
		status.URL = portalWorkspaceURL(
			config.Spec.Portal,
			workspace.Namespace,
			workspace.Name,
		)
	}

	pods := &corev1.PodList{}
	if err := r.List(
		ctx,
		pods,
		client.InNamespace(workspace.Namespace),
		client.MatchingLabels{
			builders.ManagedByLabel: builders.ManagedByValue,
			builders.WorkspaceLabel: workspace.Name,
		},
	); err != nil {
		return status, err
	}
	if pod := currentPod(pods.Items); pod != nil {
		status.PodName = pod.Name
		status.NodeName = pod.Spec.NodeName
		for _, containerStatus := range pod.Status.ContainerStatuses {
			status.RestartCount += containerStatus.RestartCount
		}
		if podReady(pod) {
			status.Phase = kasmv1alpha1.WorkspacePhaseRunning
		}
	}

	ready := metav1.ConditionFalse
	reason := "Creating"
	message := "Workspace resources are being created"
	if status.Phase == kasmv1alpha1.WorkspacePhaseRunning {
		ready = metav1.ConditionTrue
		reason = "Ready"
		message = "Workspace is ready"
	}
	meta.SetStatusCondition(&status.Conditions, metav1.Condition{
		Type:               "Ready",
		Status:             ready,
		ObservedGeneration: workspace.Generation,
		Reason:             reason,
		Message:            message,
	})
	return status, nil
}

// clusterConfig returns the singleton KasmClusterConfig, or an empty config
// when the cluster has not been configured yet.
func (r *KasmWorkspaceReconciler) clusterConfig(
	ctx context.Context,
) (*kasmv1alpha1.KasmClusterConfig, error) {
	config := &kasmv1alpha1.KasmClusterConfig{}
	if err := r.Get(ctx, types.NamespacedName{Name: kasmv1alpha1.ClusterConfigName}, config); err != nil {
		if apierrors.IsNotFound(err) {
			return &kasmv1alpha1.KasmClusterConfig{}, nil
		}
		return nil, err
	}
	return config, nil
}

func (r *KasmWorkspaceReconciler) externalNodeAddress(ctx context.Context) (string, error) {
	config, err := r.clusterConfig(ctx)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(config.Spec.ExternalNodeAddress), nil
}

// portalWorkspaceURL builds the single-entry-point URL for a workspace. It must
// stay in sync with the proxy route registered in internal/server/router.go.
func portalWorkspaceURL(
	portal kasmv1alpha1.PortalConfig,
	namespace string,
	name string,
) string {
	baseURL := strings.TrimRight(strings.TrimSpace(portal.BaseURL), "/")
	if baseURL == "" {
		return ""
	}
	return baseURL + kasmv1alpha1.PortalDesktopPathWithQuery(namespace, name)
}

func loadBalancerHost(service *corev1.Service) string {
	for _, ingress := range service.Status.LoadBalancer.Ingress {
		if ingress.Hostname != "" {
			return ingress.Hostname
		}
		if ingress.IP != "" {
			return ingress.IP
		}
	}
	return ""
}

func httpsURL(host string, port int32) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	if port == 0 || port == 443 {
		return "https://" + host
	}
	return "https://" + net.JoinHostPort(host, strconv.FormatInt(int64(port), 10))
}

// currentPod picks the pod whose state the workspace status should reflect.
//
// Taking the first pod in the list was wrong: a Recreate rollout leaves the
// outgoing pod alongside the incoming one, and List order is not defined. When
// the terminating pod came first the workspace reported Creating even though a
// healthy pod was already serving — and because pods do not trigger a
// reconcile on their own, that stale phase never corrected itself.
//
// Terminating pods are skipped outright: whatever they report is about a pod on
// its way out. A ready pod otherwise wins over a pending one.
func currentPod(pods []corev1.Pod) *corev1.Pod {
	var fallback *corev1.Pod
	for index := range pods {
		pod := &pods[index]
		if pod.DeletionTimestamp != nil {
			continue
		}
		if podReady(pod) {
			return pod
		}
		if fallback == nil {
			fallback = pod
		}
	}
	return fallback
}

func podReady(pod *corev1.Pod) bool {
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodReady && condition.Status == corev1.ConditionTrue {
			return true
		}
	}
	return false
}
