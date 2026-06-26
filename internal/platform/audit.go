package platform

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

type auditContextKey string

const (
	actorContextKey     auditContextKey = "actor"
	requestIDContextKey auditContextKey = "request-id"
)

func WithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, actorContextKey, actor)
}

func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDContextKey, requestID)
}

func (manager *WorkspaceManager) recordAudit(
	ctx context.Context,
	action string,
	workspace *kasmv1alpha1.KasmWorkspace,
	summary map[string]string,
) error {
	return manager.recordObjectAudit(
		ctx,
		action,
		auditReferenceFor(workspace, "KasmWorkspace"),
		summary,
	)
}

func (manager *WorkspaceManager) recordObjectAudit(
	ctx context.Context,
	action string,
	reference kasmv1alpha1.AuditObjectReference,
	summary map[string]string,
) error {
	actor, _ := ctx.Value(actorContextKey).(string)
	if actor == "" {
		actor = "system"
	}
	requestID, _ := ctx.Value(requestIDContextKey).(string)
	now := manager.now()
	event := &kasmv1alpha1.KasmAuditEvent{
		TypeMeta: metav1.TypeMeta{
			APIVersion: kasmv1alpha1.GroupVersion.String(),
			Kind:       "KasmAuditEvent",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: auditEventName(now),
		},
		Spec: kasmv1alpha1.KasmAuditEventSpec{
			Actor:     actor,
			Timestamp: metav1.NewTime(now),
			Action:    action,
			Object:    reference,
			RequestID: requestID,
			Result:    "success",
			Summary:   cloneSummary(summary),
		},
	}
	if err := manager.Client.Create(ctx, event); err != nil {
		return fmt.Errorf("create audit event: %w", err)
	}
	return nil
}

func auditReferenceFor(
	object metav1.Object,
	kind string,
) kasmv1alpha1.AuditObjectReference {
	apiVersion := "v1"
	if kind == "KasmWorkspace" ||
		kind == "KasmImageTemplate" ||
		kind == "KasmClusterConfig" {
		apiVersion = kasmv1alpha1.GroupVersion.String()
	}
	return kasmv1alpha1.AuditObjectReference{
		APIVersion: apiVersion,
		Kind:       kind,
		Namespace:  object.GetNamespace(),
		Name:       object.GetName(),
		UID:        string(object.GetUID()),
	}
}

func (manager *WorkspaceManager) ListAuditEvents(
	ctx context.Context,
	limit int,
) ([]kasmv1alpha1.KasmAuditEvent, error) {
	list := &kasmv1alpha1.KasmAuditEventList{}
	if err := manager.Client.List(ctx, list); err != nil {
		return nil, mapClientError(err)
	}
	sort.Slice(list.Items, func(left, right int) bool {
		return list.Items[left].Spec.Timestamp.After(
			list.Items[right].Spec.Timestamp.Time,
		)
	})
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if len(list.Items) > limit {
		list.Items = list.Items[:limit]
	}
	events := make([]kasmv1alpha1.KasmAuditEvent, len(list.Items))
	for index := range list.Items {
		events[index] = *list.Items[index].DeepCopy()
		events[index].Spec.Summary = redactAuditSummary(events[index].Spec.Summary)
	}
	return events, nil
}

func redactAuditSummary(summary map[string]string) map[string]string {
	redacted := cloneSummary(summary)
	for key := range redacted {
		upperKey := strings.ToUpper(key)
		if strings.Contains(upperKey, "PASSWORD") ||
			strings.Contains(upperKey, "TOKEN") ||
			strings.Contains(upperKey, "SECRET") ||
			strings.Contains(upperKey, "API_KEY") ||
			strings.Contains(upperKey, "VNC_PW") {
			redacted[key] = "[REDACTED]"
		}
	}
	return redacted
}

func (manager *WorkspaceManager) now() time.Time {
	if manager.Now != nil {
		return manager.Now().UTC()
	}
	return time.Now().UTC()
}

func auditEventName(now time.Time) string {
	random := make([]byte, 4)
	if _, err := rand.Read(random); err != nil {
		return "audit-" + strconv.FormatInt(now.UnixNano(), 36)
	}
	return "audit-" + strconv.FormatInt(now.UnixNano(), 36) + "-" + hex.EncodeToString(random)
}

func cloneSummary(source map[string]string) map[string]string {
	if source == nil {
		return nil
	}
	cloned := make(map[string]string, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}
