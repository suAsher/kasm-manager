package platform

import (
	"context"
	"fmt"
	"sort"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/builders"
	"wellspiking.ai/platform/kasm-manager/internal/discovery"
)

const adoptedFromAnnotation = "kasm.wellspiking.ai/adopted-from"

func (manager *WorkspaceManager) Discover(
	ctx context.Context,
	namespace string,
) ([]discovery.ScanResult, error) {
	deployments := &appsv1.DeploymentList{}
	services := &corev1.ServiceList{}
	ingresses := &networkingv1.IngressList{}
	options := []client.ListOption{}
	if namespace != "" {
		options = append(options, client.InNamespace(namespace))
	}
	if err := manager.Client.List(ctx, deployments, options...); err != nil {
		return nil, mapClientError(err)
	}
	if err := manager.Client.List(ctx, services, options...); err != nil {
		return nil, mapClientError(err)
	}
	if err := manager.Client.List(ctx, ingresses, options...); err != nil {
		return nil, mapClientError(err)
	}
	settings, err := manager.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	related := &discovery.RelatedResources{
		Services:  services.Items,
		Ingresses: ingresses.Items,
	}
	results := make([]discovery.ScanResult, 0)
	for index := range deployments.Items {
		result := discovery.ScanDeployment(
			&deployments.Items[index],
			related,
			settings.Spec.DiscoveryImagePrefixes,
		)
		if result.Candidate || result.ReadOnlyReason == "already managed" {
			results = append(results, result)
		}
	}
	sort.Slice(results, func(left, right int) bool {
		leftKey := results[left].Deployment.Namespace + "/" + results[left].Deployment.Name
		rightKey := results[right].Deployment.Namespace + "/" + results[right].Deployment.Name
		return leftKey < rightKey
	})
	return results, nil
}

func (manager *WorkspaceManager) AdoptionPlan(
	ctx context.Context,
	request AdoptionRequest,
) (*discovery.AdoptionPlan, error) {
	deployment := &appsv1.Deployment{}
	if err := manager.Client.Get(ctx, types.NamespacedName{
		Namespace: request.Namespace,
		Name:      request.Deployment,
	}, deployment); err != nil {
		return nil, mapClientError(err)
	}
	results, err := manager.Discover(ctx, request.Namespace)
	if err != nil {
		return nil, err
	}
	for _, result := range results {
		if result.Deployment.Name != deployment.Name {
			continue
		}
		plan := discovery.BuildAdoptionPlan(result, request.TargetName)
		if err := manager.enrichAdoptionPlan(ctx, result, &plan); err != nil {
			return nil, err
		}
		if !request.Confirm {
			return &plan, nil
		}
		if err := manager.confirmAdoption(
			ctx,
			deployment,
			result,
			&plan,
			request.ExpectedState,
		); err != nil {
			return nil, err
		}
		return &plan, nil
	}
	return nil, ErrNotFound
}

func (manager *WorkspaceManager) enrichAdoptionPlan(
	ctx context.Context,
	result discovery.ScanResult,
	plan *discovery.AdoptionPlan,
) error {
	if plan.Workspace == nil || result.Deployment == nil {
		return nil
	}
	for _, claimName := range result.PersistentVolumeClaims {
		claim := &corev1.PersistentVolumeClaim{}
		if err := manager.Client.Get(ctx, types.NamespacedName{
			Namespace: result.Deployment.Namespace,
			Name:      claimName,
		}, claim); err != nil {
			if apierrors.IsNotFound(err) {
				plan.Blockers = append(plan.Blockers, "referenced PVC "+claimName+" is missing")
				continue
			}
			return mapClientError(err)
		}
		plan.Resources = append(plan.Resources, discovery.ResourceSnapshot{
			APIVersion:      "v1",
			Kind:            "PersistentVolumeClaim",
			Namespace:       claim.Namespace,
			Name:            claim.Name,
			UID:             claim.UID,
			ResourceVersion: claim.ResourceVersion,
		})
	}
	for _, secretName := range result.Secrets {
		secret := &corev1.Secret{}
		if err := manager.Client.Get(ctx, types.NamespacedName{
			Namespace: result.Deployment.Namespace,
			Name:      secretName,
		}, secret); err != nil {
			if apierrors.IsNotFound(err) {
				plan.Blockers = append(plan.Blockers, "referenced Secret "+secretName+" is missing")
				continue
			}
			return mapClientError(err)
		}
		plan.Resources = append(plan.Resources, discovery.ResourceSnapshot{
			APIVersion:      "v1",
			Kind:            "Secret",
			Namespace:       secret.Namespace,
			Name:            secret.Name,
			UID:             secret.UID,
			ResourceVersion: secret.ResourceVersion,
		})
		if len(secret.Data["VNC_PW"]) > 0 || secret.StringData["VNC_PW"] != "" {
			plan.Workspace.Spec.Adoption.SourceSecretName = secret.Name
		}
	}
	sort.Slice(plan.Resources, func(left, right int) bool {
		return adoptionSnapshotKey(plan.Resources[left]) <
			adoptionSnapshotKey(plan.Resources[right])
	})
	return nil
}

func (manager *WorkspaceManager) confirmAdoption(
	ctx context.Context,
	deployment *appsv1.Deployment,
	result discovery.ScanResult,
	plan *discovery.AdoptionPlan,
	expected []discovery.ResourceSnapshot,
) error {
	if plan.Workspace == nil || len(plan.Blockers) > 0 {
		return fmt.Errorf("%w: adoption plan has blockers", ErrInvalid)
	}
	if plan.Workspace.Name != deployment.Name {
		return fmt.Errorf(
			"%w: adopted workspace name must match the source Deployment",
			ErrInvalid,
		)
	}
	if err := compareAdoptionState(expected, plan.Resources); err != nil {
		return err
	}

	objects := make([]client.Object, 0, 4)
	adoptedDeployment := deployment.DeepCopy()
	credentialName, err := manager.prepareAdoptionCredentials(
		ctx,
		plan.Workspace,
		adoptedDeployment,
		result.Secrets,
	)
	if err != nil {
		return err
	}
	plan.Workspace.Spec.Adoption.SourceSecretName = credentialName
	applyAdoptionMetadata(adoptedDeployment, plan.Workspace.Name, deployment.Name)
	applyAdoptionPodLabels(adoptedDeployment, plan.Workspace.Name)
	if err := manager.Client.Update(ctx, adoptedDeployment); err != nil {
		return mapClientError(err)
	}
	objects = append(objects, adoptedDeployment)

	if result.Service != nil {
		service := &corev1.Service{}
		if err := manager.Client.Get(ctx, client.ObjectKeyFromObject(result.Service), service); err != nil {
			return mapClientError(err)
		}
		updated := service.DeepCopy()
		applyAdoptionMetadata(updated, plan.Workspace.Name, deployment.Name)
		if err := manager.Client.Update(ctx, updated); err != nil {
			return mapClientError(err)
		}
		objects = append(objects, updated)
	}
	if result.Ingress != nil {
		ingress := &networkingv1.Ingress{}
		if err := manager.Client.Get(ctx, client.ObjectKeyFromObject(result.Ingress), ingress); err != nil {
			return mapClientError(err)
		}
		updated := ingress.DeepCopy()
		applyAdoptionMetadata(updated, plan.Workspace.Name, deployment.Name)
		if err := manager.Client.Update(ctx, updated); err != nil {
			return mapClientError(err)
		}
		objects = append(objects, updated)
	}
	for _, claimName := range result.PersistentVolumeClaims {
		claim := &corev1.PersistentVolumeClaim{}
		if err := manager.Client.Get(ctx, types.NamespacedName{
			Namespace: deployment.Namespace,
			Name:      claimName,
		}, claim); err != nil {
			return mapClientError(err)
		}
		updated := claim.DeepCopy()
		applyAdoptionLabels(updated, plan.Workspace.Name)
		if err := manager.Client.Update(ctx, updated); err != nil {
			return mapClientError(err)
		}
	}

	plan.Workspace.ApplyDefaults()
	if err := kasmv1alpha1.ValidateWorkspace(
		plan.Workspace,
		kasmv1alpha1.DefaultLimits(),
	); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err := manager.Client.Create(ctx, plan.Workspace); err != nil {
		return mapClientError(err)
	}
	for _, object := range objects {
		if err := manager.attachWorkspaceOwner(ctx, object, plan.Workspace); err != nil {
			return err
		}
	}
	if credentialName != "" {
		secret := &corev1.Secret{}
		if err := manager.Client.Get(ctx, types.NamespacedName{
			Namespace: deployment.Namespace,
			Name:      credentialName,
		}, secret); err != nil {
			return mapClientError(err)
		}
		if err := manager.attachWorkspaceOwner(ctx, secret, plan.Workspace); err != nil {
			return err
		}
	}
	return manager.recordObjectAudit(
		ctx,
		"discovery.adopt",
		auditReferenceFor(plan.Workspace, "KasmWorkspace"),
		map[string]string{"sourceDeployment": deployment.Name},
	)
}

func (manager *WorkspaceManager) prepareAdoptionCredentials(
	ctx context.Context,
	workspace *kasmv1alpha1.KasmWorkspace,
	deployment *appsv1.Deployment,
	secretNames []string,
) (string, error) {
	for _, name := range secretNames {
		secret := &corev1.Secret{}
		if err := manager.Client.Get(ctx, types.NamespacedName{
			Namespace: deployment.Namespace,
			Name:      name,
		}, secret); err != nil {
			return "", mapClientError(err)
		}
		if len(secret.Data["VNC_PW"]) == 0 && secret.StringData["VNC_PW"] == "" {
			continue
		}
		updated := secret.DeepCopy()
		applyAdoptionMetadata(updated, workspace.Name, deployment.Name)
		if err := manager.Client.Update(ctx, updated); err != nil {
			return "", mapClientError(err)
		}
		return name, nil
	}

	password := extractLiteralVNCPassword(deployment)
	if password == "" {
		generated, err := manager.passwordGenerator()()
		if err != nil {
			return "", fmt.Errorf("generate adoption VNC password: %w", err)
		}
		password = generated
	}
	name := builders.CredentialsSecretName(workspace)
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: deployment.Namespace,
			Labels: map[string]string{
				builders.ManagedByLabel: builders.ManagedByValue,
				builders.WorkspaceLabel: workspace.Name,
			},
			Annotations: map[string]string{adoptedFromAnnotation: deployment.Name},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{"VNC_PW": []byte(password)},
	}
	if err := manager.Client.Create(ctx, secret); err != nil {
		return "", mapClientError(err)
	}
	injectVNCSecret(deployment, name)
	return name, nil
}

func extractLiteralVNCPassword(deployment *appsv1.Deployment) string {
	for _, container := range deployment.Spec.Template.Spec.Containers {
		for _, variable := range container.Env {
			if variable.Name == "VNC_PW" && variable.Value != "" {
				return variable.Value
			}
		}
	}
	return ""
}

func injectVNCSecret(deployment *appsv1.Deployment, secretName string) {
	for containerIndex := range deployment.Spec.Template.Spec.Containers {
		container := &deployment.Spec.Template.Spec.Containers[containerIndex]
		found := false
		for environmentIndex := range container.Env {
			variable := &container.Env[environmentIndex]
			if variable.Name != "VNC_PW" {
				continue
			}
			found = true
			variable.Value = ""
			variable.ValueFrom = &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: secretName},
					Key:                  "VNC_PW",
				},
			}
		}
		if !found {
			container.Env = append(container.Env, corev1.EnvVar{
				Name: "VNC_PW",
				ValueFrom: &corev1.EnvVarSource{
					SecretKeyRef: &corev1.SecretKeySelector{
						LocalObjectReference: corev1.LocalObjectReference{Name: secretName},
						Key:                  "VNC_PW",
					},
				},
			})
		}
	}
}

func compareAdoptionState(
	expected []discovery.ResourceSnapshot,
	actual []discovery.ResourceSnapshot,
) error {
	if len(expected) == 0 || len(expected) != len(actual) {
		return fmt.Errorf("%w: adoption preview is stale or missing", ErrConflict)
	}
	expectedByKey := make(map[string]discovery.ResourceSnapshot, len(expected))
	for _, snapshot := range expected {
		expectedByKey[adoptionSnapshotKey(snapshot)] = snapshot
	}
	for _, snapshot := range actual {
		previous, ok := expectedByKey[adoptionSnapshotKey(snapshot)]
		if !ok ||
			previous.UID != snapshot.UID ||
			previous.ResourceVersion != snapshot.ResourceVersion {
			return fmt.Errorf("%w: adoption resource changed", ErrConflict)
		}
	}
	return nil
}

func adoptionSnapshotKey(snapshot discovery.ResourceSnapshot) string {
	return snapshot.Kind + "/" + snapshot.Namespace + "/" + snapshot.Name
}

func applyAdoptionMetadata(
	object client.Object,
	workspaceName string,
	sourceDeployment string,
) {
	applyAdoptionLabels(object, workspaceName)
	annotations := cloneStringValues(object.GetAnnotations())
	annotations[adoptedFromAnnotation] = sourceDeployment
	object.SetAnnotations(annotations)
}

func applyAdoptionLabels(object client.Object, workspaceName string) {
	labels := cloneStringValues(object.GetLabels())
	labels[builders.ManagedByLabel] = builders.ManagedByValue
	labels[builders.WorkspaceLabel] = workspaceName
	object.SetLabels(labels)
}

func applyAdoptionPodLabels(deployment *appsv1.Deployment, workspaceName string) {
	labels := cloneStringValues(deployment.Spec.Template.Labels)
	labels[builders.ManagedByLabel] = builders.ManagedByValue
	labels[builders.WorkspaceLabel] = workspaceName
	deployment.Spec.Template.Labels = labels
}

func cloneStringValues(source map[string]string) map[string]string {
	cloned := make(map[string]string, len(source)+2)
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func (manager *WorkspaceManager) attachWorkspaceOwner(
	ctx context.Context,
	object client.Object,
	workspace *kasmv1alpha1.KasmWorkspace,
) error {
	updated := object.DeepCopyObject().(client.Object)
	controller := true
	blockDeletion := true
	ownerReferences := make([]metav1.OwnerReference, 0, len(updated.GetOwnerReferences())+1)
	for _, reference := range updated.GetOwnerReferences() {
		if reference.Controller == nil || !*reference.Controller {
			ownerReferences = append(ownerReferences, reference)
		}
	}
	ownerReferences = append(ownerReferences, metav1.OwnerReference{
		APIVersion:         kasmv1alpha1.GroupVersion.String(),
		Kind:               "KasmWorkspace",
		Name:               workspace.Name,
		UID:                workspace.UID,
		Controller:         &controller,
		BlockOwnerDeletion: &blockDeletion,
	})
	updated.SetOwnerReferences(ownerReferences)
	if err := manager.Client.Update(ctx, updated); err != nil {
		return mapClientError(err)
	}
	return nil
}
