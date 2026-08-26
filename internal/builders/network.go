package builders

import (
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

func BuildService(workspace *kasmv1alpha1.KasmWorkspace) *corev1.Service {
	// Portal and Ingress workspaces are reached through the manager or an
	// ingress controller, so they stay on a ClusterIP and never consume a
	// node port. That is what makes a hundred concurrent sessions practical.
	serviceType := corev1.ServiceTypeClusterIP
	nodePort := int32(0)
	switch workspace.Spec.Access.Type {
	case kasmv1alpha1.AccessTypeNodePort:
		serviceType = corev1.ServiceTypeNodePort
		nodePort = workspace.Spec.Access.NodePort
	case kasmv1alpha1.AccessTypeLoadBalancer:
		serviceType = corev1.ServiceTypeLoadBalancer
		nodePort = workspace.Spec.Access.NodePort
	}

	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:            workspace.Name,
			Namespace:       workspace.Namespace,
			Labels:          labelsFor(workspace),
			OwnerReferences: ownerReferencesFor(workspace),
		},
		Spec: corev1.ServiceSpec{
			Type:     serviceType,
			Selector: labelsFor(workspace),
			Ports: []corev1.ServicePort{{
				Name:       "https",
				Protocol:   corev1.ProtocolTCP,
				Port:       workspace.Spec.Access.Port,
				TargetPort: intstr.FromInt32(workspace.Spec.Access.Port),
				NodePort:   nodePort,
			}},
		},
	}
}

func BuildIngress(
	workspace *kasmv1alpha1.KasmWorkspace,
	serviceName string,
) *networkingv1.Ingress {
	if workspace.Spec.Access.Type != kasmv1alpha1.AccessTypeIngress {
		return nil
	}

	pathType := networkingv1.PathTypePrefix
	ingress := &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:      workspace.Name,
			Namespace: workspace.Namespace,
			Labels:    labelsFor(workspace),
			Annotations: map[string]string{
				"nginx.ingress.kubernetes.io/backend-protocol": "HTTPS",
			},
			OwnerReferences: ownerReferencesFor(workspace),
		},
		Spec: networkingv1.IngressSpec{
			IngressClassName: stringPointer(workspace.Spec.Access.IngressClassName),
			Rules: []networkingv1.IngressRule{{
				Host: workspace.Spec.Access.Hostname,
				IngressRuleValue: networkingv1.IngressRuleValue{
					HTTP: &networkingv1.HTTPIngressRuleValue{
						Paths: []networkingv1.HTTPIngressPath{{
							Path:     "/",
							PathType: &pathType,
							Backend: networkingv1.IngressBackend{
								Service: &networkingv1.IngressServiceBackend{
									Name: serviceName,
									Port: networkingv1.ServiceBackendPort{
										Name: "https",
									},
								},
							},
						}},
					},
				},
			}},
		},
	}
	if workspace.Spec.Access.TLSSecretName != "" {
		ingress.Spec.TLS = []networkingv1.IngressTLS{{
			Hosts:      []string{workspace.Spec.Access.Hostname},
			SecretName: workspace.Spec.Access.TLSSecretName,
		}}
	}
	return ingress
}
