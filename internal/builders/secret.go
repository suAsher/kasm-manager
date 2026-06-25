package builders

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

func BuildSecret(workspace *kasmv1alpha1.KasmWorkspace, password string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:            CredentialsSecretName(workspace),
			Namespace:       workspace.Namespace,
			Labels:          labelsFor(workspace),
			OwnerReferences: ownerReferencesFor(workspace),
		},
		Type: corev1.SecretTypeOpaque,
		StringData: map[string]string{
			"VNC_PW": password,
		},
	}
}
