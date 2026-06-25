package platform

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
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
			Object: kasmv1alpha1.AuditObjectReference{
				APIVersion: kasmv1alpha1.GroupVersion.String(),
				Kind:       "KasmWorkspace",
				Namespace:  workspace.Namespace,
				Name:       workspace.Name,
				UID:        string(workspace.UID),
			},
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
