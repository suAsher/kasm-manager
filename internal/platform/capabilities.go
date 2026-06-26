package platform

import (
	"context"
	"sort"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	nodev1 "k8s.io/api/node/v1"
	storagev1 "k8s.io/api/storage/v1"
)

func (manager *WorkspaceManager) ListNamespaces(
	ctx context.Context,
) ([]NamespaceSummary, error) {
	list := &corev1.NamespaceList{}
	if err := manager.Client.List(ctx, list); err != nil {
		return nil, mapClientError(err)
	}
	namespaces := make([]NamespaceSummary, 0, len(list.Items))
	for _, namespace := range list.Items {
		namespaces = append(namespaces, NamespaceSummary{
			Name:  namespace.Name,
			Phase: namespace.Status.Phase,
		})
	}
	sort.Slice(namespaces, func(left, right int) bool {
		return namespaces[left].Name < namespaces[right].Name
	})
	return namespaces, nil
}

func (manager *WorkspaceManager) Capabilities(
	ctx context.Context,
) (*ClusterCapabilities, error) {
	settings, err := manager.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	result := &ClusterCapabilities{GPUResourceName: settings.Spec.GPUResourceName}

	nodes := &corev1.NodeList{}
	if err := manager.Client.List(ctx, nodes); err != nil {
		return nil, mapClientError(err)
	}
	for _, node := range nodes.Items {
		quantity := node.Status.Allocatable[corev1.ResourceName(result.GPUResourceName)]
		result.GPUAllocatable += quantity.Value()
	}

	storageClasses := &storagev1.StorageClassList{}
	if err := manager.Client.List(ctx, storageClasses); err != nil {
		return nil, mapClientError(err)
	}
	for _, storageClass := range storageClasses.Items {
		result.StorageClasses = append(result.StorageClasses, storageClass.Name)
	}

	ingressClasses := &networkingv1.IngressClassList{}
	if err := manager.Client.List(ctx, ingressClasses); err != nil {
		return nil, mapClientError(err)
	}
	for _, ingressClass := range ingressClasses.Items {
		result.IngressClasses = append(result.IngressClasses, ingressClass.Name)
	}

	runtimeClasses := &nodev1.RuntimeClassList{}
	if err := manager.Client.List(ctx, runtimeClasses); err != nil {
		return nil, mapClientError(err)
	}
	for _, runtimeClass := range runtimeClasses.Items {
		result.RuntimeClasses = append(result.RuntimeClasses, runtimeClass.Name)
	}

	sort.Strings(result.StorageClasses)
	sort.Strings(result.IngressClasses)
	sort.Strings(result.RuntimeClasses)
	return result, nil
}
