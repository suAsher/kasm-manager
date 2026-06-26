package platform

import (
	"context"
	"fmt"
	"sort"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	utilvalidation "k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

func (manager *WorkspaceManager) ListTemplates(
	ctx context.Context,
) ([]kasmv1alpha1.KasmImageTemplate, error) {
	list := &kasmv1alpha1.KasmImageTemplateList{}
	if err := manager.Client.List(ctx, list); err != nil {
		return nil, mapClientError(err)
	}
	templates := make([]kasmv1alpha1.KasmImageTemplate, len(list.Items))
	for index := range list.Items {
		templates[index] = *list.Items[index].DeepCopy()
	}
	sort.Slice(templates, func(left, right int) bool {
		return templates[left].Name < templates[right].Name
	})
	return templates, nil
}

func (manager *WorkspaceManager) CreateTemplate(
	ctx context.Context,
	request TemplateRequest,
) (*kasmv1alpha1.KasmImageTemplate, error) {
	if err := validateTemplateRequest(request, true); err != nil {
		return nil, err
	}
	template := &kasmv1alpha1.KasmImageTemplate{
		TypeMeta: metav1.TypeMeta{
			APIVersion: kasmv1alpha1.GroupVersion.String(),
			Kind:       "KasmImageTemplate",
		},
		ObjectMeta: metav1.ObjectMeta{Name: request.Name},
		Spec:       *request.Spec.DeepCopy(),
	}
	if err := manager.Client.Create(ctx, template); err != nil {
		return nil, mapClientError(err)
	}
	if err := manager.recordObjectAudit(
		ctx,
		"template.create",
		auditReferenceFor(template, "KasmImageTemplate"),
		nil,
	); err != nil {
		return nil, err
	}
	return template.DeepCopy(), nil
}

func (manager *WorkspaceManager) UpdateTemplate(
	ctx context.Context,
	name string,
	request TemplateRequest,
) (*kasmv1alpha1.KasmImageTemplate, error) {
	request.Name = name
	if err := validateTemplateRequest(request, true); err != nil {
		return nil, err
	}
	current := &kasmv1alpha1.KasmImageTemplate{}
	if err := manager.Client.Get(ctx, client.ObjectKey{Name: name}, current); err != nil {
		return nil, mapClientError(err)
	}
	updated := current.DeepCopy()
	updated.Spec = *request.Spec.DeepCopy()
	if err := manager.Client.Update(ctx, updated); err != nil {
		return nil, mapClientError(err)
	}
	if err := manager.recordObjectAudit(
		ctx,
		"template.update",
		auditReferenceFor(updated, "KasmImageTemplate"),
		nil,
	); err != nil {
		return nil, err
	}
	return updated.DeepCopy(), nil
}

func (manager *WorkspaceManager) DeleteTemplate(
	ctx context.Context,
	name string,
) error {
	template := &kasmv1alpha1.KasmImageTemplate{}
	if err := manager.Client.Get(ctx, client.ObjectKey{Name: name}, template); err != nil {
		return mapClientError(err)
	}
	if err := manager.Client.Delete(ctx, template); err != nil {
		return mapClientError(err)
	}
	return manager.recordObjectAudit(
		ctx,
		"template.delete",
		auditReferenceFor(template, "KasmImageTemplate"),
		nil,
	)
}

func validateTemplateRequest(request TemplateRequest, requireName bool) error {
	if requireName && request.Name == "" {
		return fmt.Errorf("%w: template name is required", ErrInvalid)
	}
	if messages := utilvalidation.IsDNS1123Subdomain(request.Name); len(messages) > 0 {
		return fmt.Errorf("%w: invalid template name", ErrInvalid)
	}
	if request.Spec.Image.Repository == "" {
		return fmt.Errorf("%w: template image is required", ErrInvalid)
	}
	return nil
}
