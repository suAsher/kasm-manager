package v1alpha1

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	utilvalidation "k8s.io/apimachinery/pkg/util/validation"
)

const (
	defaultNodePortMin int32 = 30000
	defaultNodePortMax int32 = 32767
)

var (
	imageReferencePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/@-]*$`)
	reservedEnvironment   = map[string]struct{}{
		"DISPLAY":   {},
		"HOME":      {},
		"KASM_PORT": {},
		"VNC_PW":    {},
	}
)

func DefaultLimits() WorkspaceLimits {
	return WorkspaceLimits{
		MinCPU:    resource.MustParse("100m"),
		MaxCPU:    resource.MustParse("16"),
		MinMemory: resource.MustParse("256Mi"),
		MaxMemory: resource.MustParse("64Gi"),
		MinDisk:   resource.MustParse("1Gi"),
		MaxDisk:   resource.MustParse("1Ti"),
		MaxGPU:    8,
	}
}

func ValidateWorkspace(workspace *KasmWorkspace, limits WorkspaceLimits) error {
	if workspace == nil {
		return errors.New("workspace is required")
	}

	var errs []error
	errs = append(errs, validateMetadata(workspace)...)
	errs = append(errs, validateImage(workspace.Spec.Image)...)
	errs = append(errs, validateState(workspace.Spec)...)
	errs = append(errs, validateResources(workspace.Spec.Resources, limits)...)
	errs = append(errs, validateStorage(workspace.Spec.Storage, limits)...)
	errs = append(errs, validateAccess(workspace.Spec.Access)...)
	errs = append(errs, validateEnvironment(workspace.Spec.Env)...)
	errs = append(errs, validatePodOptions(workspace.Spec.PodOptions)...)
	errs = append(errs, validateAdoption(workspace.Spec.Adoption)...)

	return errors.Join(errs...)
}

func ValidateStorageResize(current, desired resource.Quantity) error {
	if desired.Cmp(current) < 0 {
		return fmt.Errorf(
			"persistent volumes cannot be shrunk: current size %s, desired size %s",
			current.String(),
			desired.String(),
		)
	}
	return nil
}

func validateMetadata(workspace *KasmWorkspace) []error {
	var errs []error
	if workspace.Name != "" {
		for _, message := range utilvalidation.IsDNS1123Subdomain(workspace.Name) {
			errs = append(errs, fmt.Errorf("invalid workspace name: %s", message))
		}
	}
	if workspace.Namespace != "" {
		for _, message := range utilvalidation.IsDNS1123Label(workspace.Namespace) {
			errs = append(errs, fmt.Errorf("invalid namespace: %s", message))
		}
	}
	return errs
}

func validateImage(image ImageSpec) []error {
	var errs []error
	if image.Repository == "" {
		errs = append(errs, errors.New("image repository is required"))
	} else if strings.TrimSpace(image.Repository) != image.Repository ||
		!imageReferencePattern.MatchString(image.Repository) {
		errs = append(errs, errors.New("image repository is invalid"))
	}

	switch image.PullPolicy {
	case "", corev1.PullAlways, corev1.PullIfNotPresent, corev1.PullNever:
	default:
		errs = append(errs, fmt.Errorf("unsupported image pull policy %q", image.PullPolicy))
	}
	return errs
}

func validateState(spec KasmWorkspaceSpec) []error {
	var errs []error
	switch spec.DesiredState {
	case DesiredStateRunning, DesiredStateStopped:
	default:
		errs = append(errs, fmt.Errorf("unsupported desired state %q", spec.DesiredState))
	}
	switch spec.HealthMode {
	case HealthModeStandard, HealthModeCompatible, HealthModeHTTP:
	default:
		errs = append(errs, fmt.Errorf("unsupported health mode %q", spec.HealthMode))
	}
	return errs
}

func validateResources(resources WorkspaceResources, limits WorkspaceLimits) []error {
	var errs []error
	errs = append(errs, validateOptionalQuantityRange(
		"CPU request",
		resources.CPURequest,
		limits.MinCPU,
		limits.MaxCPU,
	)...)
	errs = append(errs, validateOptionalQuantityRange("CPU limit", resources.CPULimit, limits.MinCPU, limits.MaxCPU)...)
	errs = append(errs, validateOptionalQuantityRange(
		"memory request",
		resources.MemoryRequest,
		limits.MinMemory,
		limits.MaxMemory,
	)...)
	errs = append(errs, validateOptionalQuantityRange(
		"memory limit",
		resources.MemoryLimit,
		limits.MinMemory,
		limits.MaxMemory,
	)...)

	if !resources.CPURequest.IsZero() && !resources.CPULimit.IsZero() &&
		resources.CPURequest.Cmp(resources.CPULimit) > 0 {
		errs = append(errs, errors.New("CPU request must not exceed limit"))
	}
	if !resources.MemoryRequest.IsZero() && !resources.MemoryLimit.IsZero() &&
		resources.MemoryRequest.Cmp(resources.MemoryLimit) > 0 {
		errs = append(errs, errors.New("memory request must not exceed limit"))
	}
	errs = append(errs, validateGPU(resources.GPU, limits)...)
	return errs
}

func validateGPU(gpu GPUResources, limits WorkspaceLimits) []error {
	var errs []error
	// Checked ahead of the mode switch: a negative count reads as "no GPU" to
	// EffectiveGPUMode, so it would otherwise slip through unreported.
	if gpu.Count < 0 {
		errs = append(errs, errors.New("GPU count must not be negative"))
	}

	switch EffectiveGPUMode(gpu) {
	case GPUModeNone:
		return errs
	case GPUModeExclusive:
		if limits.MaxGPU > 0 && gpu.Count > limits.MaxGPU {
			errs = append(errs, fmt.Errorf("GPU count must not exceed %d", limits.MaxGPU))
		}
		if gpu.Count > 0 && gpu.ResourceName == "" {
			errs = append(errs, errors.New("GPU resource name is required when GPU count is greater than zero"))
		}
	case GPUModeShared:
		if gpu.Cores < 0 || gpu.Cores > 100 {
			errs = append(errs, errors.New("shared GPU cores must be between 0 and 100"))
		}
		if gpu.MemoryMiB < 0 {
			errs = append(errs, errors.New("shared GPU memory must not be negative"))
		}
	default:
		errs = append(errs, fmt.Errorf("unsupported GPU mode %q", gpu.Mode))
	}
	return errs
}

func validateOptionalQuantityRange(
	name string,
	value resource.Quantity,
	minimum resource.Quantity,
	maximum resource.Quantity,
) []error {
	if value.IsZero() {
		return nil
	}
	return validateQuantityRange(name, value, minimum, maximum)
}

func validateStorage(storage WorkspaceStorage, limits WorkspaceLimits) []error {
	if !storage.Enabled {
		return nil
	}

	var errs []error
	if storage.ExistingClaimName != "" {
		for _, message := range utilvalidation.IsDNS1123Subdomain(storage.ExistingClaimName) {
			errs = append(errs, fmt.Errorf("invalid existing claim name: %s", message))
		}
		return errs
	}
	if storage.StorageClassName == "" {
		errs = append(errs, errors.New("storageClassName is required when creating a persistent volume"))
	}
	errs = append(errs, validateQuantityRange("disk size", storage.Size, limits.MinDisk, limits.MaxDisk)...)
	return errs
}

func validateAccess(access WorkspaceAccess) []error {
	var errs []error
	if access.Port < 1 || access.Port > 65535 {
		errs = append(errs, errors.New("container port must be between 1 and 65535"))
	}

	switch access.Type {
	case AccessTypePortal:
		if access.NodePort != 0 {
			errs = append(errs, errors.New("nodePort must not be set for Portal access"))
		}
	case AccessTypeNodePort:
		if access.NodePort != 0 &&
			(access.NodePort < defaultNodePortMin || access.NodePort > defaultNodePortMax) {
			errs = append(
				errs,
				fmt.Errorf(
					"nodePort must be between %d and %d",
					defaultNodePortMin,
					defaultNodePortMax,
				),
			)
		}
	case AccessTypeLoadBalancer:
	case AccessTypeIngress:
		if access.Hostname == "" {
			errs = append(errs, errors.New("hostname is required for Ingress access"))
		} else {
			for _, message := range utilvalidation.IsDNS1123Subdomain(access.Hostname) {
				errs = append(errs, fmt.Errorf("invalid Ingress hostname: %s", message))
			}
		}
	default:
		errs = append(errs, fmt.Errorf("unsupported access type %q", access.Type))
	}
	return errs
}

func validateEnvironment(environment []corev1.EnvVar) []error {
	var errs []error
	seen := make(map[string]struct{}, len(environment))
	for _, variable := range environment {
		if _, reserved := reservedEnvironment[variable.Name]; reserved {
			errs = append(errs, fmt.Errorf("%s is managed by the platform", variable.Name))
		}
		if messages := utilvalidation.IsEnvVarName(variable.Name); len(messages) > 0 {
			errs = append(errs, fmt.Errorf("invalid environment variable %q: %s", variable.Name, messages[0]))
		}
		if _, duplicate := seen[variable.Name]; duplicate {
			errs = append(errs, fmt.Errorf("environment variable %q is duplicated", variable.Name))
		}
		seen[variable.Name] = struct{}{}
	}
	return errs
}

func validatePodOptions(options WorkspacePodOptions) []error {
	var errs []error
	if options.HomeMountPath == "" || !strings.HasPrefix(options.HomeMountPath, "/") {
		errs = append(errs, errors.New("home mount path must be absolute"))
	}
	if options.ShmSize.Sign() <= 0 {
		errs = append(errs, errors.New("/dev/shm size must be greater than zero"))
	}
	return errs
}

func validateAdoption(adoption *WorkspaceAdoption) []error {
	if adoption == nil {
		return nil
	}

	var errs []error
	if adoption.Mode != "ImportCurrent" {
		errs = append(errs, fmt.Errorf("unsupported adoption mode %q", adoption.Mode))
	}
	if adoption.SourceDeploymentName == "" {
		errs = append(errs, errors.New("source Deployment is required for imported workspaces"))
	}

	for _, source := range []struct {
		label string
		name  string
	}{
		{label: "source Deployment", name: adoption.SourceDeploymentName},
		{label: "source Service", name: adoption.SourceServiceName},
		{label: "source Ingress", name: adoption.SourceIngressName},
		{label: "source Secret", name: adoption.SourceSecretName},
	} {
		if source.name == "" {
			continue
		}
		for _, message := range utilvalidation.IsDNS1123Subdomain(source.name) {
			errs = append(errs, fmt.Errorf("invalid %s name: %s", source.label, message))
		}
	}
	return errs
}

func validateQuantityRange(
	name string,
	value resource.Quantity,
	minimum resource.Quantity,
	maximum resource.Quantity,
) []error {
	if value.Sign() <= 0 {
		return []error{fmt.Errorf("%s must be greater than zero", name)}
	}
	var errs []error
	if !minimum.IsZero() && value.Cmp(minimum) < 0 {
		errs = append(errs, fmt.Errorf("%s must be at least %s", name, minimum.String()))
	}
	if !maximum.IsZero() && value.Cmp(maximum) > 0 {
		errs = append(errs, fmt.Errorf("%s must not exceed %s", name, maximum.String()))
	}
	return errs
}
