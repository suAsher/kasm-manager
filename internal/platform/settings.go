package platform

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

const clusterConfigName = "cluster"

func (manager *WorkspaceManager) GetSettings(
	ctx context.Context,
) (*kasmv1alpha1.KasmClusterConfig, error) {
	config := &kasmv1alpha1.KasmClusterConfig{}
	if err := manager.Client.Get(ctx, client.ObjectKey{Name: clusterConfigName}, config); err != nil {
		if apierrors.IsNotFound(err) {
			return defaultClusterConfig(), nil
		}
		return nil, mapClientError(err)
	}
	return config.DeepCopy(), nil
}

func (manager *WorkspaceManager) UpdateSettings(
	ctx context.Context,
	spec kasmv1alpha1.KasmClusterConfigSpec,
) (*kasmv1alpha1.KasmClusterConfig, error) {
	applyClusterConfigDefaults(&spec)
	if err := validateClusterConfig(spec); err != nil {
		return nil, err
	}
	current := &kasmv1alpha1.KasmClusterConfig{}
	key := client.ObjectKey{Name: clusterConfigName}
	err := manager.Client.Get(ctx, key, current)
	var updated *kasmv1alpha1.KasmClusterConfig
	switch {
	case apierrors.IsNotFound(err):
		updated = &kasmv1alpha1.KasmClusterConfig{
			TypeMeta: metav1.TypeMeta{
				APIVersion: kasmv1alpha1.GroupVersion.String(),
				Kind:       "KasmClusterConfig",
			},
			ObjectMeta: metav1.ObjectMeta{Name: clusterConfigName},
			Spec:       *spec.DeepCopy(),
		}
		if err := manager.Client.Create(ctx, updated); err != nil {
			return nil, mapClientError(err)
		}
	case err != nil:
		return nil, mapClientError(err)
	default:
		updated = current.DeepCopy()
		updated.Spec = *spec.DeepCopy()
		if err := manager.Client.Update(ctx, updated); err != nil {
			return nil, mapClientError(err)
		}
	}
	if err := manager.recordObjectAudit(
		ctx,
		"settings.update",
		auditReferenceFor(updated, "KasmClusterConfig"),
		nil,
	); err != nil {
		return nil, err
	}
	return updated.DeepCopy(), nil
}

func defaultClusterConfig() *kasmv1alpha1.KasmClusterConfig {
	config := &kasmv1alpha1.KasmClusterConfig{
		TypeMeta: metav1.TypeMeta{
			APIVersion: kasmv1alpha1.GroupVersion.String(),
			Kind:       "KasmClusterConfig",
		},
		ObjectMeta: metav1.ObjectMeta{Name: clusterConfigName},
	}
	applyClusterConfigDefaults(&config.Spec)
	return config
}

func applyClusterConfigDefaults(spec *kasmv1alpha1.KasmClusterConfigSpec) {
	if spec.DefaultStorageClass == "" {
		spec.DefaultStorageClass = "ebs-ssd"
	}
	if spec.DefaultDiskSize.IsZero() {
		spec.DefaultDiskSize = resource.MustParse("20Gi")
	}
	if spec.DefaultShmSize.IsZero() {
		spec.DefaultShmSize = resource.MustParse("1Gi")
	}
	if spec.NodePortMin == 0 {
		spec.NodePortMin = 30000
	}
	if spec.NodePortMax == 0 {
		spec.NodePortMax = 32767
	}
	if spec.GPUResourceName == "" {
		spec.GPUResourceName = "nvidia.com/gpu"
	}
	if len(spec.DiscoveryImagePrefixes) == 0 {
		spec.DiscoveryImagePrefixes = []string{"kasmweb/", "/kasmweb/"}
	}
	if spec.Limits.MaxGPU == 0 {
		spec.Limits = kasmv1alpha1.DefaultLimits()
	}
}

func validateClusterConfig(spec kasmv1alpha1.KasmClusterConfigSpec) error {
	if spec.NodePortMin < 30000 ||
		spec.NodePortMax > 32767 ||
		spec.NodePortMin > spec.NodePortMax {
		return fmt.Errorf("%w: invalid NodePort range", ErrInvalid)
	}
	if spec.DefaultDiskSize.Sign() <= 0 || spec.DefaultShmSize.Sign() <= 0 {
		return fmt.Errorf("%w: storage and shared memory sizes must be positive", ErrInvalid)
	}
	return nil
}
