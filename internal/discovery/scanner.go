package discovery

import (
	"sort"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"

	"wellspiking.ai/platform/kasm-manager/internal/builders"
)

const DiscoveryLabel = "kasm.wellspiking.ai/discover"

var defaultImagePrefixes = []string{
	"kasmweb/",
	"/kasmweb/",
	"kasm/",
}

type RelatedResources struct {
	Services  []corev1.Service
	Ingresses []networkingv1.Ingress
}

type ScanResult struct {
	Candidate              bool                  `json:"candidate"`
	ReadOnlyReason         string                `json:"readOnlyReason,omitempty"`
	Deployment             *appsv1.Deployment    `json:"deployment,omitempty"`
	ContainerName          string                `json:"containerName,omitempty"`
	Image                  string                `json:"image,omitempty"`
	Port                   int32                 `json:"port,omitempty"`
	Service                *corev1.Service       `json:"service,omitempty"`
	Ingress                *networkingv1.Ingress `json:"ingress,omitempty"`
	PersistentVolumeClaims []string              `json:"persistentVolumeClaims,omitempty"`
	Secrets                []string              `json:"secrets,omitempty"`
}

func ScanDeployment(
	deployment *appsv1.Deployment,
	related *RelatedResources,
	imagePrefixes []string,
) ScanResult {
	if deployment == nil {
		return ScanResult{ReadOnlyReason: "deployment is required"}
	}
	result := ScanResult{Deployment: sanitizedDeployment(deployment)}
	if deployment.Labels[builders.ManagedByLabel] == builders.ManagedByValue {
		result.ReadOnlyReason = "already managed"
		return result
	}

	container, port := candidateContainer(deployment)
	if container != nil {
		result.ContainerName = container.Name
		result.Image = container.Image
		result.Port = port
	}
	prefixes := imagePrefixes
	if len(prefixes) == 0 {
		prefixes = defaultImagePrefixes
	}
	explicit := strings.EqualFold(deployment.Labels[DiscoveryLabel], "true")
	result.Candidate = explicit ||
		(container != nil && port == 6901 && imageMatches(container.Image, prefixes))
	if !result.Candidate {
		result.ReadOnlyReason = "image and port do not match Kasm discovery rules"
		return result
	}

	result.PersistentVolumeClaims = referencedPVCs(deployment)
	result.Secrets = referencedSecrets(deployment)
	if related != nil {
		result.Service = matchingService(deployment, related.Services)
		if result.Service != nil {
			result.Ingress = matchingIngress(
				deployment.Namespace,
				result.Service.Name,
				related.Ingresses,
			)
		}
	}
	return result
}

func sanitizedDeployment(deployment *appsv1.Deployment) *appsv1.Deployment {
	sanitized := deployment.DeepCopy()
	for containerIndex := range sanitized.Spec.Template.Spec.Containers {
		container := &sanitized.Spec.Template.Spec.Containers[containerIndex]
		for environmentIndex := range container.Env {
			variable := &container.Env[environmentIndex]
			if variable.Value != "" && sensitiveEnvironmentName(variable.Name) {
				variable.Value = "[REDACTED]"
			}
		}
	}
	return sanitized
}

func sensitiveEnvironmentName(name string) bool {
	upperName := strings.ToUpper(name)
	for _, token := range []string{"PASSWORD", "PASS", "TOKEN", "SECRET", "API_KEY", "VNC_PW"} {
		if strings.Contains(upperName, token) {
			return true
		}
	}
	return false
}

func candidateContainer(deployment *appsv1.Deployment) (*corev1.Container, int32) {
	for index := range deployment.Spec.Template.Spec.Containers {
		container := &deployment.Spec.Template.Spec.Containers[index]
		for _, port := range container.Ports {
			if port.ContainerPort == 6901 {
				return container, port.ContainerPort
			}
		}
	}
	if len(deployment.Spec.Template.Spec.Containers) == 0 {
		return nil, 0
	}
	container := &deployment.Spec.Template.Spec.Containers[0]
	if len(container.Ports) > 0 {
		return container, container.Ports[0].ContainerPort
	}
	return container, 0
}

func imageMatches(image string, prefixes []string) bool {
	lowerImage := strings.ToLower(image)
	for _, prefix := range prefixes {
		if prefix != "" && strings.Contains(lowerImage, strings.ToLower(prefix)) {
			return true
		}
	}
	return false
}

func matchingService(
	deployment *appsv1.Deployment,
	services []corev1.Service,
) *corev1.Service {
	for index := range services {
		service := &services[index]
		if service.Namespace != deployment.Namespace ||
			len(service.Spec.Selector) == 0 ||
			!selectorMatches(service.Spec.Selector, deployment.Spec.Template.Labels) {
			continue
		}
		return service.DeepCopy()
	}
	return nil
}

func selectorMatches(selector map[string]string, labels map[string]string) bool {
	for key, value := range selector {
		if labels[key] != value {
			return false
		}
	}
	return true
}

func matchingIngress(
	namespace string,
	serviceName string,
	ingresses []networkingv1.Ingress,
) *networkingv1.Ingress {
	for index := range ingresses {
		ingress := &ingresses[index]
		if ingress.Namespace != namespace {
			continue
		}
		for _, rule := range ingress.Spec.Rules {
			if rule.HTTP == nil {
				continue
			}
			for _, path := range rule.HTTP.Paths {
				if path.Backend.Service != nil &&
					path.Backend.Service.Name == serviceName {
					return ingress.DeepCopy()
				}
			}
		}
	}
	return nil
}

func referencedPVCs(deployment *appsv1.Deployment) []string {
	names := map[string]struct{}{}
	for _, volume := range deployment.Spec.Template.Spec.Volumes {
		if volume.PersistentVolumeClaim != nil {
			names[volume.PersistentVolumeClaim.ClaimName] = struct{}{}
		}
	}
	return sortedKeys(names)
}

func referencedSecrets(deployment *appsv1.Deployment) []string {
	names := map[string]struct{}{}
	for _, container := range deployment.Spec.Template.Spec.Containers {
		for _, source := range container.EnvFrom {
			if source.SecretRef != nil {
				names[source.SecretRef.Name] = struct{}{}
			}
		}
		for _, variable := range container.Env {
			if variable.ValueFrom != nil && variable.ValueFrom.SecretKeyRef != nil {
				names[variable.ValueFrom.SecretKeyRef.Name] = struct{}{}
			}
		}
	}
	for _, secret := range deployment.Spec.Template.Spec.ImagePullSecrets {
		names[secret.Name] = struct{}{}
	}
	return sortedKeys(names)
}

func sortedKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
