package builders

import (
	"fmt"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

const DefaultPermissionImage = "docker.io/library/busybox@sha256:7edf5efe6b86dbf01ccc3c76b32a37e8e23b84e6e154768e241e31446e89f780"

type DeploymentOptions struct {
	PermissionImage string
	SharedGPU       kasmv1alpha1.SharedGPUConfig
	Session         kasmv1alpha1.SessionPolicy
}

func PermissionImageOrDefault(image string) string {
	image = strings.TrimSpace(image)
	if image == "" {
		return DefaultPermissionImage
	}
	return image
}

func BuildDeployment(
	workspace *kasmv1alpha1.KasmWorkspace,
	secretName string,
	claimName string,
) *appsv1.Deployment {
	return BuildDeploymentWithOptions(workspace, secretName, claimName, DeploymentOptions{})
}

func BuildDeploymentWithOptions(
	workspace *kasmv1alpha1.KasmWorkspace,
	secretName string,
	claimName string,
	options DeploymentOptions,
) *appsv1.Deployment {
	labels := labelsFor(workspace)
	replicas := int32(1)
	if workspace.Spec.DesiredState == kasmv1alpha1.DesiredStateStopped {
		replicas = 0
	}

	podSpec := corev1.PodSpec{
		SecurityContext: &corev1.PodSecurityContext{
			RunAsNonRoot: boolPointer(true),
			RunAsUser:    int64Pointer(1000),
			RunAsGroup:   int64Pointer(1000),
			FSGroup:      int64Pointer(1000),
		},
		Containers: []corev1.Container{
			buildWorkspaceContainer(workspace, secretName, claimName, options),
		},
		NodeSelector: gpuNodeSelector(
			workspace.Spec.Resources.GPU,
			options.SharedGPU,
			workspace.Spec.Scheduling.NodeSelector,
		),
		Tolerations:      append([]corev1.Toleration(nil), workspace.Spec.Scheduling.Tolerations...),
		ImagePullSecrets: append([]corev1.LocalObjectReference(nil), workspace.Spec.PodOptions.ImagePullSecrets...),
	}
	if workspace.Spec.Scheduling.Affinity != nil {
		podSpec.Affinity = workspace.Spec.Scheduling.Affinity.DeepCopy()
	}
	if workspace.Spec.Scheduling.RuntimeClassName != "" {
		podSpec.RuntimeClassName = stringPointer(workspace.Spec.Scheduling.RuntimeClassName)
	}
	if workspace.Spec.PodOptions.TerminationGracePeriodSeconds != nil {
		podSpec.TerminationGracePeriodSeconds = int64Pointer(
			*workspace.Spec.PodOptions.TerminationGracePeriodSeconds,
		)
	}
	if claimName != "" {
		podSpec.InitContainers = []corev1.Container{
			buildPermissionInitContainer(PermissionImageOrDefault(options.PermissionImage)),
		}
	}
	podSpec.Volumes = buildVolumes(workspace, claimName)

	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:            workspace.Name,
			Namespace:       workspace.Namespace,
			Labels:          cloneStringMap(labels),
			OwnerReferences: ownerReferencesFor(workspace),
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: int32Pointer(replicas),
			Strategy: appsv1.DeploymentStrategy{
				Type: appsv1.RecreateDeploymentStrategyType,
			},
			Selector: &metav1.LabelSelector{
				MatchLabels: cloneStringMap(labels),
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels:      cloneStringMap(labels),
					Annotations: restartAnnotations(workspace),
				},
				Spec: podSpec,
			},
		},
	}
}

func restartAnnotations(workspace *kasmv1alpha1.KasmWorkspace) map[string]string {
	annotations := map[string]string{}
	if workspace.Annotations != nil {
		if restartedAt := workspace.Annotations[kasmv1alpha1.RestartedAtAnnotation]; restartedAt != "" {
			annotations[kasmv1alpha1.RestartedAtAnnotation] = restartedAt
		}
	}
	// Chromium reads its policy once at start, and a file mounted with subPath
	// never sees a ConfigMap update, so an edited allowlist has to roll the pod
	// to mean anything.
	if checksum := BrowserPolicyChecksum(workspace); checksum != "" {
		annotations[BrowserPolicyChecksumAnnotation] = checksum
	}
	if len(annotations) == 0 {
		return nil
	}
	return annotations
}

func buildWorkspaceContainer(
	workspace *kasmv1alpha1.KasmWorkspace,
	secretName string,
	claimName string,
	options DeploymentOptions,
) corev1.Container {
	requests := corev1.ResourceList{}
	limits := corev1.ResourceList{}
	if !workspace.Spec.Resources.CPURequest.IsZero() {
		requests[corev1.ResourceCPU] = workspace.Spec.Resources.CPURequest.DeepCopy()
	}
	if !workspace.Spec.Resources.MemoryRequest.IsZero() {
		requests[corev1.ResourceMemory] = workspace.Spec.Resources.MemoryRequest.DeepCopy()
	}
	if !workspace.Spec.Resources.CPULimit.IsZero() {
		limits[corev1.ResourceCPU] = workspace.Spec.Resources.CPULimit.DeepCopy()
	}
	if !workspace.Spec.Resources.MemoryLimit.IsZero() {
		limits[corev1.ResourceMemory] = workspace.Spec.Resources.MemoryLimit.DeepCopy()
	}
	for name, quantity := range gpuResources(workspace.Spec.Resources.GPU, options.SharedGPU) {
		requests[name] = quantity.DeepCopy()
		limits[name] = quantity.DeepCopy()
	}

	startupProbe, readinessProbe, livenessProbe := buildProbes(workspace)
	container := corev1.Container{
		Name:            "kasm",
		Image:           workspace.Spec.Image.Repository,
		ImagePullPolicy: workspace.Spec.Image.PullPolicy,
		Ports: []corev1.ContainerPort{{
			Name:          "https",
			ContainerPort: workspace.Spec.Access.Port,
			Protocol:      corev1.ProtocolTCP,
		}},
		EnvFrom: []corev1.EnvFromSource{{
			SecretRef: &corev1.SecretEnvSource{
				LocalObjectReference: corev1.LocalObjectReference{Name: secretName},
			},
		}},
		Env: mergeEnvironment(
			gpuEnvironment(workspace.Spec.Resources.GPU, options.SharedGPU),
			sessionEnvironment(options.Session),
			workspace.Spec.Env,
		),
		Resources: corev1.ResourceRequirements{
			Requests: requests,
			Limits:   limits,
		},
		SecurityContext: &corev1.SecurityContext{
			RunAsNonRoot:             boolPointer(true),
			RunAsUser:                int64Pointer(1000),
			RunAsGroup:               int64Pointer(1000),
			AllowPrivilegeEscalation: boolPointer(false),
		},
		StartupProbe:   startupProbe,
		ReadinessProbe: readinessProbe,
		LivenessProbe:  livenessProbe,
		VolumeMounts: []corev1.VolumeMount{{
			Name:      "shm",
			MountPath: "/dev/shm",
		}},
	}
	if _, mount := browserPolicyVolumes(workspace); mount != nil {
		container.VolumeMounts = append(container.VolumeMounts, *mount)
	}
	if claimName != "" {
		container.VolumeMounts = append(container.VolumeMounts, corev1.VolumeMount{
			Name:      "data",
			MountPath: workspace.Spec.PodOptions.HomeMountPath,
			SubPath:   "home",
		})
		if workspace.Spec.Storage.MountDataPath {
			container.VolumeMounts = append(container.VolumeMounts, corev1.VolumeMount{
				Name:      "data",
				MountPath: "/data",
				SubPath:   "data",
			})
		}
	}
	return container
}

func buildPermissionInitContainer(image string) corev1.Container {
	return corev1.Container{
		Name:    "fix-permissions",
		Image:   image,
		Command: []string{"sh", "-c", "mkdir -p /mnt/data/home /mnt/data/data && chown -R 1000:1000 /mnt/data"},
		SecurityContext: &corev1.SecurityContext{
			RunAsUser:                int64Pointer(0),
			AllowPrivilegeEscalation: boolPointer(false),
		},
		VolumeMounts: []corev1.VolumeMount{{
			Name:      "data",
			MountPath: "/mnt/data",
		}},
	}
}

func buildVolumes(
	workspace *kasmv1alpha1.KasmWorkspace,
	claimName string,
) []corev1.Volume {
	volumes := []corev1.Volume{{
		Name: "shm",
		VolumeSource: corev1.VolumeSource{
			EmptyDir: &corev1.EmptyDirVolumeSource{
				Medium:    corev1.StorageMediumMemory,
				SizeLimit: quantityPointer(workspace.Spec.PodOptions.ShmSize.DeepCopy()),
			},
		},
	}}
	if volume, _ := browserPolicyVolumes(workspace); volume != nil {
		volumes = append(volumes, *volume)
	}
	if claimName != "" {
		volumes = append(volumes, corev1.Volume{
			Name: "data",
			VolumeSource: corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
					ClaimName: claimName,
				},
			},
		})
	}
	return volumes
}

func buildProbes(
	workspace *kasmv1alpha1.KasmWorkspace,
) (*corev1.Probe, *corev1.Probe, *corev1.Probe) {
	port := workspace.Spec.Access.Port
	switch workspace.Spec.HealthMode {
	case kasmv1alpha1.HealthModeStandard:
		return standardProbe(30), standardProbe(3), standardProbe(3)
	case kasmv1alpha1.HealthModeHTTP:
		// Readiness stays cheap and fast to react: a desktop that stops
		// answering leaves the Service endpoints, so the portal reports it as
		// unreachable instead of leaving somebody watching a spinner.
		//
		// Liveness is deliberately slow. Restarting throws away whatever the
		// person had open, so it must mean "this desktop has not answered a
		// single request in a minute and a half", not "this desktop was busy".
		return httpProbe(port, 30, 3),
			httpProbe(port, 3, 3),
			httpProbe(port, 6, 15)
	default:
		return compatibleProbe(port, 30),
			compatibleProbe(port, 3),
			compatibleProbe(port, 3)
	}
}

const httpProbeTimeoutSeconds = 5

// httpProbeCommand asks the desktop for an HTTP response and judges only whether
// one arrived.
//
// An exec probe rather than httpGet because KasmVNC answers 401 to an
// unauthenticated request, and kubelet counts anything outside 2xx-3xx as a
// failure — it would restart every healthy desktop.
//
// It cannot lean on curl's exit status either. KasmVNC closes the connection
// abruptly after that 401, so curl reports an unexpected EOF and exits 56 even
// though the desktop answered perfectly well; a probe built on the exit status
// would have restart-looped all hundred desktops. What distinguishes a live
// desktop from a deadlocked one is whether a status line came back at all, which
// is exactly what %{http_code} reports: any status means alive, and the literal
// 000 means nothing was received.
func httpProbeCommand(port int32) []string {
	return []string{"sh", "-c", fmt.Sprintf(
		`code=$(curl -ks -o /dev/null -m %d -w '%%{http_code}' https://127.0.0.1:%d/); [ "$code" != "000" ]`,
		httpProbeTimeoutSeconds,
		port,
	)}
}

func httpProbe(port int32, failureThreshold int32, periodSeconds int32) *corev1.Probe {
	return &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{
			Exec: &corev1.ExecAction{Command: httpProbeCommand(port)},
		},
		PeriodSeconds:    periodSeconds,
		TimeoutSeconds:   httpProbeTimeoutSeconds + 1,
		FailureThreshold: failureThreshold,
	}
}

func standardProbe(failureThreshold int32) *corev1.Probe {
	return &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{
			Exec: &corev1.ExecAction{
				Command: []string{"/opt/kasm/bin/healthcheck.sh"},
			},
		},
		PeriodSeconds:    10,
		TimeoutSeconds:   5,
		FailureThreshold: failureThreshold,
	}
}

func compatibleProbe(port int32, failureThreshold int32) *corev1.Probe {
	return &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{
			TCPSocket: &corev1.TCPSocketAction{
				Port: intstr.FromInt32(port),
			},
		},
		PeriodSeconds:    10,
		TimeoutSeconds:   3,
		FailureThreshold: failureThreshold,
	}
}

func quantityPointer(value resource.Quantity) *resource.Quantity {
	return &value
}

func cloneStringMap(source map[string]string) map[string]string {
	if source == nil {
		return nil
	}
	cloned := make(map[string]string, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}
