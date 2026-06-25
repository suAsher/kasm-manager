package builders

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

func BuildPVC(workspace *kasmv1alpha1.KasmWorkspace) *corev1.PersistentVolumeClaim {
	if !workspace.Spec.Storage.Enabled || workspace.Spec.Storage.ExistingClaimName != "" {
		return nil
	}

	return &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      DataClaimName(workspace),
			Namespace: workspace.Namespace,
			Labels:    labelsFor(workspace),
			Annotations: map[string]string{
				"kasm.wellspiking.ai/retained": "true",
			},
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{
				corev1.ReadWriteOnce,
			},
			StorageClassName: stringPointer(workspace.Spec.Storage.StorageClassName),
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{
					corev1.ResourceStorage: workspace.Spec.Storage.Size.DeepCopy(),
				},
			},
		},
	}
}
