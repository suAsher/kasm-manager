package platform

import (
	"context"
	"errors"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/builders"
)

func (manager *WorkspaceManager) Action(
	ctx context.Context,
	namespace string,
	name string,
	request ActionRequest,
) (*ActionResult, error) {
	workspace, err := manager.getWorkspace(ctx, namespace, name)
	if err != nil {
		return nil, err
	}

	switch request.Action {
	case "start":
		updated := workspace.DeepCopy()
		updated.Spec.DesiredState = kasmv1alpha1.DesiredStateRunning
		err = manager.updateActionWorkspace(ctx, updated, "workspace.start")
	case "stop":
		updated := workspace.DeepCopy()
		updated.Spec.DesiredState = kasmv1alpha1.DesiredStateStopped
		err = manager.updateActionWorkspace(ctx, updated, "workspace.stop")
	case "restart":
		err = manager.restartWorkspace(ctx, workspace, "workspace.restart")
	case "rebuild":
		err = manager.rebuildWorkspace(ctx, workspace)
	case "clone":
		return manager.cloneWorkspace(ctx, workspace, request)
	case "reset-password":
		err = manager.resetPassword(ctx, workspace)
	default:
		return nil, fmt.Errorf("%w: unsupported action %q", ErrInvalid, request.Action)
	}
	if err != nil {
		return nil, err
	}
	return &ActionResult{
		Action:    request.Action,
		Namespace: workspace.Namespace,
		Name:      workspace.Name,
	}, nil
}

func (manager *WorkspaceManager) updateActionWorkspace(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
	auditAction string,
) error {
	if err := manager.Client.Update(ctx, workspace); err != nil {
		return mapClientError(err)
	}
	return manager.recordAudit(ctx, auditAction, workspace, nil)
}

func (manager *WorkspaceManager) restartWorkspace(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
	auditAction string,
) error {
	updated := workspace.DeepCopy()
	annotations := make(map[string]string, len(workspace.Annotations)+1)
	for key, value := range workspace.Annotations {
		annotations[key] = value
	}
	annotations[RestartedAtAnnotation] = manager.now().Format(time.RFC3339Nano)
	updated.Annotations = annotations
	if err := manager.Client.Update(ctx, updated); err != nil {
		return mapClientError(err)
	}
	return manager.recordAudit(ctx, auditAction, updated, nil)
}

func (manager *WorkspaceManager) rebuildWorkspace(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	pod, err := manager.managedPod(ctx, workspace)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if err == nil {
		if err := manager.Client.Delete(ctx, pod); err != nil {
			return mapClientError(err)
		}
	}
	return manager.recordAudit(ctx, "workspace.rebuild", workspace, nil)
}

func (manager *WorkspaceManager) cloneWorkspace(
	ctx context.Context,
	source *kasmv1alpha1.KasmWorkspace,
	request ActionRequest,
) (*ActionResult, error) {
	targetNamespace := request.TargetNamespace
	if targetNamespace == "" {
		targetNamespace = source.Namespace
	}
	if request.TargetName == "" {
		return nil, fmt.Errorf("%w: clone target name is required", ErrInvalid)
	}
	spec := *source.Spec.DeepCopy()
	spec.Adoption = nil
	cloned, err := manager.Create(ctx, CreateWorkspaceRequest{
		Metadata: WorkspaceMetadataInput{
			Name:      request.TargetName,
			Namespace: targetNamespace,
		},
		Spec: spec,
	})
	if err != nil {
		return nil, err
	}
	if err := manager.recordAudit(ctx, "workspace.clone", source, map[string]string{
		"targetNamespace": cloned.Namespace,
		"targetName":      cloned.Name,
	}); err != nil {
		return nil, err
	}
	return &ActionResult{
		Action:    request.Action,
		Namespace: cloned.Namespace,
		Name:      cloned.Name,
	}, nil
}

func (manager *WorkspaceManager) resetPassword(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	secret := &corev1.Secret{}
	key := types.NamespacedName{
		Namespace: workspace.Namespace,
		Name:      builders.CredentialsSecretName(workspace),
	}
	if err := manager.Client.Get(ctx, key, secret); err != nil {
		return mapClientError(err)
	}
	if !controlledForWorkspace(secret, workspace) {
		return ErrForbidden
	}
	password, err := manager.passwordGenerator()()
	if err != nil {
		return fmt.Errorf("generate VNC password: %w", err)
	}
	updatedSecret := secret.DeepCopy()
	data := make(map[string][]byte, len(secret.Data)+1)
	for name, value := range secret.Data {
		data[name] = append([]byte(nil), value...)
	}
	data["VNC_PW"] = []byte(password)
	updatedSecret.Data = data
	updatedSecret.StringData = nil
	if err := manager.Client.Update(ctx, updatedSecret); err != nil {
		return mapClientError(err)
	}
	return manager.restartWorkspace(ctx, workspace, "workspace.reset-password")
}
