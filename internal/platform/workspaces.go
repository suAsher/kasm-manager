package platform

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/builders"
	"wellspiking.ai/platform/kasm-manager/internal/security"
)

type WorkspaceManager struct {
	Client            client.Client
	PodLogs           PodLogReader
	Now               func() time.Time
	PasswordGenerator func() (string, error)
}

const credentialSourceAnnotation = "kasm.wellspiking.ai/credential-source"
const credentialSourceCustomCreate = "custom-create"

func (manager *WorkspaceManager) List(
	ctx context.Context,
	filter WorkspaceFilter,
) ([]WorkspaceSummary, error) {
	workspaces := &kasmv1alpha1.KasmWorkspaceList{}
	options := []client.ListOption{}
	if filter.Namespace != "" {
		options = append(options, client.InNamespace(filter.Namespace))
	}
	if err := manager.Client.List(ctx, workspaces, options...); err != nil {
		return nil, mapClientError(err)
	}

	summaries := make([]WorkspaceSummary, 0, len(workspaces.Items))
	for index := range workspaces.Items {
		workspace := &workspaces.Items[index]
		if !matchesWorkspaceFilter(workspace, filter) {
			continue
		}
		summaries = append(summaries, summaryFor(workspace))
	}
	sort.Slice(summaries, func(left, right int) bool {
		if summaries[left].Namespace == summaries[right].Namespace {
			return summaries[left].Name < summaries[right].Name
		}
		return summaries[left].Namespace < summaries[right].Namespace
	})
	return summaries, nil
}

func (manager *WorkspaceManager) Create(
	ctx context.Context,
	request CreateWorkspaceRequest,
) (*kasmv1alpha1.KasmWorkspace, error) {
	if request.Metadata.Name == "" || request.Metadata.Namespace == "" {
		return nil, fmt.Errorf("%w: workspace name and namespace are required", ErrInvalid)
	}
	workspace := &kasmv1alpha1.KasmWorkspace{
		TypeMeta: metav1.TypeMeta{
			APIVersion: kasmv1alpha1.GroupVersion.String(),
			Kind:       "KasmWorkspace",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      request.Metadata.Name,
			Namespace: request.Metadata.Namespace,
		},
		Spec: *request.Spec.DeepCopy(),
	}
	workspace.ApplyDefaults()
	if err := kasmv1alpha1.ValidateWorkspace(workspace, kasmv1alpha1.DefaultLimits()); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	credentials, err := NormalizeWorkspaceCredentials(request.Credentials)
	if err != nil {
		return nil, err
	}

	namespaceCreated, err := manager.ensureNamespace(
		ctx,
		request.Metadata.Namespace,
		request.Metadata.CreateNamespace,
	)
	if err != nil {
		return nil, err
	}
	credentialSecretCreated := false
	if credentials.Mode == CredentialModeCustom {
		if err := manager.createCustomCredentialSecret(ctx, workspace, credentials.Password); err != nil {
			return nil, err
		}
		credentialSecretCreated = true
	}
	if err := manager.Client.Create(ctx, workspace); err != nil {
		if credentialSecretCreated {
			_ = manager.deleteCreatedCredentialSecret(ctx, workspace)
		}
		return nil, mapClientError(err)
	}
	if err := manager.recordAudit(ctx, "workspace.create", workspace, map[string]string{
		"namespaceCreated": fmt.Sprintf("%t", namespaceCreated),
	}); err != nil {
		return nil, err
	}
	return workspace.DeepCopy(), nil
}

func (manager *WorkspaceManager) BatchCreate(
	ctx context.Context,
	request BatchCreateWorkspaceRequest,
) (*BatchCreateWorkspaceResult, error) {
	metadata := request.Metadata
	if metadata.NamePrefix == "" || metadata.Namespace == "" {
		return nil, fmt.Errorf("%w: workspace name prefix and namespace are required", ErrInvalid)
	}
	if metadata.Count < 1 || metadata.Count > MaxBatchCreateWorkspaces {
		return nil, fmt.Errorf(
			"%w: batch count must be between 1 and %d",
			ErrInvalid,
			MaxBatchCreateWorkspaces,
		)
	}
	startIndex := metadata.StartIndex
	if startIndex == 0 {
		startIndex = 1
	}
	if startIndex < 0 {
		return nil, fmt.Errorf("%w: batch start index must be non-negative", ErrInvalid)
	}
	if _, err := NormalizeWorkspaceCredentials(request.Credentials); err != nil {
		return nil, err
	}

	names := make([]string, 0, metadata.Count)
	for offset := int32(0); offset < metadata.Count; offset++ {
		name := fmt.Sprintf("%s-%d", metadata.NamePrefix, startIndex+offset)
		workspace := &kasmv1alpha1.KasmWorkspace{
			TypeMeta: metav1.TypeMeta{
				APIVersion: kasmv1alpha1.GroupVersion.String(),
				Kind:       "KasmWorkspace",
			},
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: metadata.Namespace,
			},
			Spec: *request.Spec.DeepCopy(),
		}
		workspace.ApplyDefaults()
		if err := kasmv1alpha1.ValidateWorkspace(workspace, kasmv1alpha1.DefaultLimits()); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		names = append(names, name)
	}

	workspaces := make([]*kasmv1alpha1.KasmWorkspace, 0, len(names))
	for index, name := range names {
		createRequest := CreateWorkspaceRequest{
			Metadata: WorkspaceMetadataInput{
				Name:            name,
				Namespace:       metadata.Namespace,
				CreateNamespace: metadata.CreateNamespace && index == 0,
			},
			Credentials: request.Credentials,
			Spec:        request.Spec,
		}
		workspace, err := manager.Create(ctx, createRequest)
		if err != nil {
			return nil, err
		}
		workspaces = append(workspaces, workspace)
	}
	return &BatchCreateWorkspaceResult{Workspaces: workspaces}, nil
}

func (manager *WorkspaceManager) Get(
	ctx context.Context,
	namespace string,
	name string,
) (*WorkspaceDetail, error) {
	workspace, err := manager.getWorkspace(ctx, namespace, name)
	if err != nil {
		return nil, err
	}
	detail := &WorkspaceDetail{Workspace: workspace.DeepCopy()}

	pod, err := manager.managedPod(ctx, workspace)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if err == nil {
		detail.Pod = pod
	}

	service := &corev1.Service{}
	if err := manager.Client.Get(
		ctx,
		types.NamespacedName{Namespace: namespace, Name: name},
		service,
	); err == nil {
		detail.Service = service
	} else if !apierrors.IsNotFound(err) {
		return nil, mapClientError(err)
	}

	if workspace.Spec.Storage.Enabled {
		pvc := &corev1.PersistentVolumeClaim{}
		if err := manager.Client.Get(ctx, types.NamespacedName{
			Namespace: namespace,
			Name:      builders.DataClaimName(workspace),
		}, pvc); err == nil {
			detail.PVC = pvc
		} else if !apierrors.IsNotFound(err) {
			return nil, mapClientError(err)
		}
	}

	events, err := manager.workspaceEvents(ctx, workspace)
	if err != nil {
		return nil, err
	}
	detail.Events = events
	return detail, nil
}

func (manager *WorkspaceManager) Update(
	ctx context.Context,
	namespace string,
	name string,
	request UpdateWorkspaceRequest,
) (*kasmv1alpha1.KasmWorkspace, error) {
	current, err := manager.getWorkspace(ctx, namespace, name)
	if err != nil {
		return nil, err
	}
	updated := current.DeepCopy()
	updated.Spec = *request.Spec.DeepCopy()
	updated.ApplyDefaults()
	if err := kasmv1alpha1.ValidateWorkspace(updated, kasmv1alpha1.DefaultLimits()); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err := manager.validateStorageUpdate(ctx, current, updated); err != nil {
		return nil, err
	}
	if err := manager.Client.Update(ctx, updated); err != nil {
		return nil, mapClientError(err)
	}
	if err := manager.recordAudit(ctx, "workspace.update", updated, nil); err != nil {
		return nil, err
	}
	return updated.DeepCopy(), nil
}

func (manager *WorkspaceManager) Delete(
	ctx context.Context,
	namespace string,
	name string,
) error {
	workspace, err := manager.getWorkspace(ctx, namespace, name)
	if err != nil {
		return err
	}
	if err := manager.Client.Delete(ctx, workspace); err != nil {
		return mapClientError(err)
	}
	return manager.recordAudit(ctx, "workspace.delete", workspace, map[string]string{
		"pvcRetained": "true",
	})
}

func (manager *WorkspaceManager) Credentials(
	ctx context.Context,
	namespace string,
	name string,
) (WorkspaceCredentials, error) {
	workspace, err := manager.getWorkspace(ctx, namespace, name)
	if err != nil {
		return WorkspaceCredentials{}, err
	}
	secret := &corev1.Secret{}
	if err := manager.Client.Get(ctx, types.NamespacedName{
		Namespace: namespace,
		Name:      credentialSecretName(workspace),
	}, secret); err != nil {
		return WorkspaceCredentials{}, mapClientError(err)
	}
	if !controlledForWorkspace(secret, workspace) {
		return WorkspaceCredentials{}, ErrForbidden
	}
	password := string(secret.Data["VNC_PW"])
	if password == "" {
		password = secret.StringData["VNC_PW"]
	}
	if password == "" {
		return WorkspaceCredentials{}, fmt.Errorf("%w: credentials are unavailable", ErrNotFound)
	}
	return WorkspaceCredentials{Username: "kasm_user", Password: password}, nil
}

func (manager *WorkspaceManager) Logs(
	ctx context.Context,
	namespace string,
	name string,
	options LogOptions,
) (string, error) {
	if manager.PodLogs == nil {
		return "", ErrForbidden
	}
	workspace, err := manager.getWorkspace(ctx, namespace, name)
	if err != nil {
		return "", err
	}
	pod, err := manager.managedPod(ctx, workspace)
	if err != nil {
		return "", err
	}
	if !podHasContainer(pod, options.Container) {
		return "", fmt.Errorf("%w: container not found", ErrNotFound)
	}
	if options.TailLines < 1 || options.TailLines > 2000 {
		return "", fmt.Errorf("%w: invalid log tail", ErrInvalid)
	}
	logs, err := manager.PodLogs.Read(
		ctx,
		namespace,
		pod.Name,
		options.Container,
		options.TailLines,
	)
	if err != nil {
		return "", fmt.Errorf("read Pod logs: %w", err)
	}
	return logs, nil
}

func (manager *WorkspaceManager) ensureNamespace(
	ctx context.Context,
	name string,
	create bool,
) (bool, error) {
	namespace := &corev1.Namespace{}
	err := manager.Client.Get(ctx, types.NamespacedName{Name: name}, namespace)
	if err == nil {
		return false, nil
	}
	if !apierrors.IsNotFound(err) {
		return false, mapClientError(err)
	}
	if !create {
		return false, fmt.Errorf("%w: namespace %s", ErrNotFound, name)
	}
	namespace = &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}}
	if err := manager.Client.Create(ctx, namespace); err != nil {
		return false, mapClientError(err)
	}
	return true, nil
}

func (manager *WorkspaceManager) getWorkspace(
	ctx context.Context,
	namespace string,
	name string,
) (*kasmv1alpha1.KasmWorkspace, error) {
	workspace := &kasmv1alpha1.KasmWorkspace{}
	if err := manager.Client.Get(
		ctx,
		types.NamespacedName{Namespace: namespace, Name: name},
		workspace,
	); err != nil {
		return nil, mapClientError(err)
	}
	return workspace, nil
}

func (manager *WorkspaceManager) createCustomCredentialSecret(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
	password string,
) error {
	secret := builders.BuildSecret(workspace, password)
	secret.OwnerReferences = nil
	if secret.Annotations == nil {
		secret.Annotations = map[string]string{}
	}
	secret.Annotations[credentialSourceAnnotation] = credentialSourceCustomCreate
	secret.StringData = nil
	secret.Data = map[string][]byte{"VNC_PW": []byte(password)}
	if err := manager.Client.Create(ctx, secret); err != nil {
		return mapClientError(err)
	}
	return nil
}

func (manager *WorkspaceManager) deleteCreatedCredentialSecret(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      builders.CredentialsSecretName(workspace),
			Namespace: workspace.Namespace,
		},
	}
	if err := manager.Client.Delete(ctx, secret); err != nil && !apierrors.IsNotFound(err) {
		return mapClientError(err)
	}
	return nil
}

func (manager *WorkspaceManager) managedPod(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) (*corev1.Pod, error) {
	pods := &corev1.PodList{}
	if err := manager.Client.List(
		ctx,
		pods,
		client.InNamespace(workspace.Namespace),
		client.MatchingLabels{
			builders.ManagedByLabel: builders.ManagedByValue,
			builders.WorkspaceLabel: workspace.Name,
		},
	); err != nil {
		return nil, mapClientError(err)
	}
	if len(pods.Items) == 0 {
		return nil, ErrNotFound
	}
	sort.Slice(pods.Items, func(left, right int) bool {
		return pods.Items[left].CreationTimestamp.After(
			pods.Items[right].CreationTimestamp.Time,
		)
	})
	return pods.Items[0].DeepCopy(), nil
}

func (manager *WorkspaceManager) workspaceEvents(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) ([]corev1.Event, error) {
	list := &corev1.EventList{}
	if err := manager.Client.List(ctx, list, client.InNamespace(workspace.Namespace)); err != nil {
		return nil, mapClientError(err)
	}
	events := make([]corev1.Event, 0)
	for index := range list.Items {
		if list.Items[index].InvolvedObject.UID == workspace.UID {
			events = append(events, *list.Items[index].DeepCopy())
		}
	}
	sort.Slice(events, func(left, right int) bool {
		return eventTime(events[left]).After(eventTime(events[right]))
	})
	return events, nil
}

func (manager *WorkspaceManager) validateStorageUpdate(
	ctx context.Context,
	current *kasmv1alpha1.KasmWorkspace,
	updated *kasmv1alpha1.KasmWorkspace,
) error {
	if !current.Spec.Storage.Enabled || !updated.Spec.Storage.Enabled {
		return nil
	}
	pvc := &corev1.PersistentVolumeClaim{}
	if err := manager.Client.Get(ctx, types.NamespacedName{
		Namespace: current.Namespace,
		Name:      builders.DataClaimName(current),
	}, pvc); err != nil {
		if apierrors.IsNotFound(err) {
			return nil
		}
		return mapClientError(err)
	}
	if err := kasmv1alpha1.ValidateStorageResize(
		pvc.Spec.Resources.Requests[corev1.ResourceStorage],
		updated.Spec.Storage.Size,
	); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return nil
}

func (manager *WorkspaceManager) passwordGenerator() func() (string, error) {
	if manager.PasswordGenerator != nil {
		return manager.PasswordGenerator
	}
	return security.GenerateVNCPassphrase
}

func matchesWorkspaceFilter(
	workspace *kasmv1alpha1.KasmWorkspace,
	filter WorkspaceFilter,
) bool {
	if filter.Phase != "" && string(workspace.Status.Phase) != filter.Phase {
		return false
	}
	if filter.Image != "" &&
		!strings.Contains(strings.ToLower(workspace.Spec.Image.Repository), strings.ToLower(filter.Image)) {
		return false
	}
	if filter.AccessType != "" && string(workspace.Spec.Access.Type) != filter.AccessType {
		return false
	}
	return !filter.GPUOnly || workspace.Spec.Resources.GPU.Count > 0
}

func summaryFor(workspace *kasmv1alpha1.KasmWorkspace) WorkspaceSummary {
	return WorkspaceSummary{
		AccessLinkExpiresAt: accessLinkExpiry(workspace),
		LastSessionAt:       annotationTime(workspace, kasmv1alpha1.LastSessionAtAnnotation),
		Namespace:           workspace.Namespace,
		Name:                workspace.Name,
		DisplayName:         workspace.Spec.DisplayName,
		Image:               workspace.Spec.Image.Repository,
		Phase:               workspace.Status.Phase,
		AccessType:          workspace.Spec.Access.Type,
		URL:                 workspace.Status.URL,
		NodeName:            workspace.Status.NodeName,
		NodePort:            workspace.Status.NodePort,
		RestartCount:        workspace.Status.RestartCount,
		GPU:                 workspace.Spec.Resources.GPU,
		Resources:           workspace.Spec.Resources,
	}
}

func managedForWorkspace(labels map[string]string, workspaceName string) bool {
	return labels[builders.ManagedByLabel] == builders.ManagedByValue &&
		labels[builders.WorkspaceLabel] == workspaceName
}

func credentialSecretName(workspace *kasmv1alpha1.KasmWorkspace) string {
	if workspace.Spec.Adoption != nil &&
		workspace.Spec.Adoption.Mode == "ImportCurrent" &&
		workspace.Spec.Adoption.SourceSecretName != "" {
		return workspace.Spec.Adoption.SourceSecretName
	}
	return builders.CredentialsSecretName(workspace)
}

func controlledForWorkspace(
	object metav1.Object,
	workspace *kasmv1alpha1.KasmWorkspace,
) bool {
	if !managedForWorkspace(object.GetLabels(), workspace.Name) {
		return false
	}
	for _, reference := range object.GetOwnerReferences() {
		if reference.UID == workspace.UID &&
			reference.Kind == "KasmWorkspace" &&
			reference.Name == workspace.Name {
			return true
		}
	}
	return len(object.GetOwnerReferences()) == 0 &&
		object.GetAnnotations()[credentialSourceAnnotation] == credentialSourceCustomCreate
}

func podHasContainer(pod *corev1.Pod, name string) bool {
	for _, container := range pod.Spec.Containers {
		if container.Name == name {
			return true
		}
	}
	for _, container := range pod.Spec.InitContainers {
		if container.Name == name {
			return true
		}
	}
	return false
}

func eventTime(event corev1.Event) time.Time {
	if !event.EventTime.IsZero() {
		return event.EventTime.Time
	}
	if !event.LastTimestamp.IsZero() {
		return event.LastTimestamp.Time
	}
	return event.CreationTimestamp.Time
}

func mapClientError(err error) error {
	switch {
	case apierrors.IsNotFound(err):
		return fmt.Errorf("%w: %v", ErrNotFound, err)
	case apierrors.IsAlreadyExists(err), apierrors.IsConflict(err):
		return fmt.Errorf("%w: %v", ErrConflict, err)
	case apierrors.IsForbidden(err), apierrors.IsUnauthorized(err):
		return fmt.Errorf("%w: %v", ErrForbidden, err)
	default:
		return err
	}
}

// accessLinkExpiry reads the recorded expiry of the last issued access link. An
// unparseable or absent value reads as "no link", which is the safe answer: it
// prompts an operator to issue one rather than to trust a link that may not
// exist.
func accessLinkExpiry(workspace *kasmv1alpha1.KasmWorkspace) time.Time {
	return annotationTime(workspace, kasmv1alpha1.AccessLinkExpiresAtAnnotation)
}

// annotationTime reads a timestamp an operator's tooling wrote onto a workspace.
// Absent or unparseable reads as zero, which every caller treats as "unknown"
// rather than as a value.
func annotationTime(workspace *kasmv1alpha1.KasmWorkspace, annotation string) time.Time {
	raw := workspace.Annotations[annotation]
	if raw == "" {
		return time.Time{}
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}
	}
	return parsed.UTC()
}
