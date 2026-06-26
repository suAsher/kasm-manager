package platform

import (
	"context"
	"fmt"
	"sort"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

func (manager *WorkspaceManager) ListVolumes(
	ctx context.Context,
	namespace string,
) ([]corev1.PersistentVolumeClaim, error) {
	list := &corev1.PersistentVolumeClaimList{}
	options := []client.ListOption{}
	if namespace != "" {
		options = append(options, client.InNamespace(namespace))
	}
	if err := manager.Client.List(ctx, list, options...); err != nil {
		return nil, mapClientError(err)
	}
	volumes := make([]corev1.PersistentVolumeClaim, len(list.Items))
	for index := range list.Items {
		volumes[index] = *list.Items[index].DeepCopy()
	}
	sort.Slice(volumes, func(left, right int) bool {
		if volumes[left].Namespace == volumes[right].Namespace {
			return volumes[left].Name < volumes[right].Name
		}
		return volumes[left].Namespace < volumes[right].Namespace
	})
	return volumes, nil
}

func (manager *WorkspaceManager) ResizeVolume(
	ctx context.Context,
	namespace string,
	name string,
	size resource.Quantity,
) (*corev1.PersistentVolumeClaim, error) {
	if size.Sign() <= 0 {
		return nil, fmt.Errorf("%w: volume size must be greater than zero", ErrInvalid)
	}
	current := &corev1.PersistentVolumeClaim{}
	if err := manager.Client.Get(
		ctx,
		types.NamespacedName{Namespace: namespace, Name: name},
		current,
	); err != nil {
		return nil, mapClientError(err)
	}
	currentSize := current.Spec.Resources.Requests[corev1.ResourceStorage]
	if err := kasmv1alpha1.ValidateStorageResize(currentSize, size); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	updated := current.DeepCopy()
	if updated.Spec.Resources.Requests == nil {
		updated.Spec.Resources.Requests = corev1.ResourceList{}
	}
	updated.Spec.Resources.Requests[corev1.ResourceStorage] = size.DeepCopy()
	if err := manager.Client.Update(ctx, updated); err != nil {
		return nil, mapClientError(err)
	}
	if err := manager.recordObjectAudit(
		ctx,
		"volume.resize",
		auditReferenceFor(updated, "PersistentVolumeClaim"),
		map[string]string{"size": size.String()},
	); err != nil {
		return nil, err
	}
	return updated.DeepCopy(), nil
}

func (manager *WorkspaceManager) DeleteVolume(
	ctx context.Context,
	namespace string,
	name string,
	confirmName string,
) error {
	if name == "" || confirmName != name {
		return fmt.Errorf("%w: confirmName must match the volume name", ErrInvalid)
	}
	volume := &corev1.PersistentVolumeClaim{}
	if err := manager.Client.Get(
		ctx,
		types.NamespacedName{Namespace: namespace, Name: name},
		volume,
	); err != nil {
		return mapClientError(err)
	}
	if err := manager.Client.Delete(ctx, volume); err != nil {
		return mapClientError(err)
	}
	return manager.recordObjectAudit(
		ctx,
		"volume.delete",
		auditReferenceFor(volume, "PersistentVolumeClaim"),
		nil,
	)
}
