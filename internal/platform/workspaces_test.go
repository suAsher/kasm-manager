package platform

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	nodev1 "k8s.io/api/node/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/builders"
)

const sharedTestCredential = "shared-test-credential"
const unexpectedRandomModeCredential = "unexpected-random-mode-credential"

func TestWorkspaceManagerCreateCanCreateNamespaceAndAudit(t *testing.T) {
	k8sClient := newPlatformFakeClient(t)
	manager := newTestWorkspaceManager(k8sClient, nil)
	request := CreateWorkspaceRequest{
		Metadata: WorkspaceMetadataInput{
			Name:            "browser-1",
			Namespace:       "team-a",
			CreateNamespace: true,
		},
		Spec: kasmv1alpha1.KasmWorkspaceSpec{
			Image: kasmv1alpha1.ImageSpec{Repository: "example/chromium:latest"},
		},
	}

	workspace, err := manager.Create(WithActor(context.Background(), "admin"), request)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if workspace.Spec.Access.Port != 6901 ||
		workspace.Spec.Storage.StorageClassName != "" {
		t.Fatalf("defaults were not applied: %#v", workspace.Spec)
	}
	namespace := &corev1.Namespace{}
	if err := k8sClient.Get(context.Background(), client.ObjectKey{Name: "team-a"}, namespace); err != nil {
		t.Fatalf("namespace was not created: %v", err)
	}
	audits := &kasmv1alpha1.KasmAuditEventList{}
	if err := k8sClient.List(context.Background(), audits); err != nil {
		t.Fatalf("list audit events: %v", err)
	}
	if len(audits.Items) != 1 {
		t.Fatalf("audit event count = %d", len(audits.Items))
	}
	audit := audits.Items[0]
	if audit.Spec.Actor != "admin" ||
		audit.Spec.Action != "workspace.create" ||
		audit.Spec.Summary["namespaceCreated"] != "true" {
		t.Fatalf("audit event = %#v", audit.Spec)
	}
}

func TestWorkspaceManagerCreateCanUseCustomCredentialPassword(t *testing.T) {
	k8sClient := newPlatformFakeClient(t)
	manager := newTestWorkspaceManager(k8sClient, nil)

	workspace, err := manager.Create(
		WithActor(context.Background(), "admin"),
		CreateWorkspaceRequest{
			Metadata: WorkspaceMetadataInput{
				Name:            "browser-1",
				Namespace:       "team-a",
				CreateNamespace: true,
			},
			Credentials: WorkspaceCredentialInput{
				Mode:     CredentialModeCustom,
				Password: sharedTestCredential,
			},
			Spec: kasmv1alpha1.KasmWorkspaceSpec{
				Image: kasmv1alpha1.ImageSpec{Repository: "example/chromium:latest"},
			},
		},
	)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	secret := &corev1.Secret{}
	if err := k8sClient.Get(
		context.Background(),
		types.NamespacedName{Namespace: "team-a", Name: "browser-1-credentials"},
		secret,
	); err != nil {
		t.Fatalf("get credentials Secret: %v", err)
	}
	if secretPassword(secret) != sharedTestCredential {
		t.Fatalf("secret password = %q", secretPassword(secret))
	}
	if !managedForWorkspace(secret.Labels, workspace.Name) {
		t.Fatalf("secret labels = %#v", secret.Labels)
	}
	credentials, err := manager.Credentials(context.Background(), "team-a", "browser-1")
	if err != nil {
		t.Fatalf("Credentials() error = %v", err)
	}
	if credentials.Password != sharedTestCredential {
		t.Fatalf("credentials password = %q", credentials.Password)
	}
	if strings.Contains(fmt.Sprintf("%#v", workspace.Spec), sharedTestCredential) {
		t.Fatalf("workspace spec leaked credential: %#v", workspace.Spec)
	}
}

func TestWorkspaceManagerBatchCreateCreatesNumberedWorkspaces(t *testing.T) {
	k8sClient := newPlatformFakeClient(t)
	manager := newTestWorkspaceManager(k8sClient, nil)

	result, err := manager.BatchCreate(
		WithActor(context.Background(), "admin"),
		BatchCreateWorkspaceRequest{
			Metadata: BatchWorkspaceMetadataInput{
				NamePrefix:      "browser",
				Namespace:       "team-a",
				CreateNamespace: true,
				Count:           3,
				StartIndex:      2,
			},
			Spec: kasmv1alpha1.KasmWorkspaceSpec{
				Image: kasmv1alpha1.ImageSpec{Repository: "example/chromium:latest"},
			},
		},
	)
	if err != nil {
		t.Fatalf("BatchCreate() error = %v", err)
	}
	if len(result.Workspaces) != 3 {
		t.Fatalf("workspace count = %d", len(result.Workspaces))
	}
	for offset, workspace := range result.Workspaces {
		wantName := fmt.Sprintf("browser-%d", offset+2)
		if workspace.Name != wantName || workspace.Namespace != "team-a" {
			t.Fatalf("workspace[%d] = %s/%s", offset, workspace.Namespace, workspace.Name)
		}
		stored := &kasmv1alpha1.KasmWorkspace{}
		if err := k8sClient.Get(
			context.Background(),
			types.NamespacedName{Namespace: "team-a", Name: wantName},
			stored,
		); err != nil {
			t.Fatalf("get created workspace %s: %v", wantName, err)
		}
	}
	namespace := &corev1.Namespace{}
	if err := k8sClient.Get(context.Background(), client.ObjectKey{Name: "team-a"}, namespace); err != nil {
		t.Fatalf("namespace was not created: %v", err)
	}
	audits := &kasmv1alpha1.KasmAuditEventList{}
	if err := k8sClient.List(context.Background(), audits); err != nil {
		t.Fatalf("list audit events: %v", err)
	}
	if len(audits.Items) != 3 {
		t.Fatalf("audit event count = %d", len(audits.Items))
	}
}

func TestWorkspaceManagerBatchCreateUsesSameCustomPassword(t *testing.T) {
	k8sClient := newPlatformFakeClient(t)
	manager := newTestWorkspaceManager(k8sClient, nil)

	result, err := manager.BatchCreate(
		WithActor(context.Background(), "admin"),
		BatchCreateWorkspaceRequest{
			Metadata: BatchWorkspaceMetadataInput{
				NamePrefix:      "browser",
				Namespace:       "team-a",
				CreateNamespace: true,
				Count:           3,
				StartIndex:      1,
			},
			Credentials: WorkspaceCredentialInput{
				Mode:     CredentialModeCustom,
				Password: sharedTestCredential,
			},
			Spec: kasmv1alpha1.KasmWorkspaceSpec{
				Image: kasmv1alpha1.ImageSpec{Repository: "example/chromium:latest"},
			},
		},
	)
	if err != nil {
		t.Fatalf("BatchCreate() error = %v", err)
	}
	if len(result.Workspaces) != 3 {
		t.Fatalf("workspace count = %d", len(result.Workspaces))
	}
	for index := 1; index <= 3; index++ {
		secret := &corev1.Secret{}
		name := fmt.Sprintf("browser-%d-credentials", index)
		if err := k8sClient.Get(
			context.Background(),
			types.NamespacedName{Namespace: "team-a", Name: name},
			secret,
		); err != nil {
			t.Fatalf("get credentials Secret %s: %v", name, err)
		}
		if secretPassword(secret) != sharedTestCredential {
			t.Fatalf("%s password = %q", name, secretPassword(secret))
		}
	}
}

func TestWorkspaceManagerBatchCreateValidatesInput(t *testing.T) {
	manager := newTestWorkspaceManager(newPlatformFakeClient(t), nil)
	for _, metadata := range []BatchWorkspaceMetadataInput{
		{NamePrefix: "", Namespace: "team-a", Count: 1},
		{NamePrefix: "browser", Namespace: "", Count: 1},
		{NamePrefix: "browser", Namespace: "team-a", Count: 0},
		{NamePrefix: "browser", Namespace: "team-a", Count: MaxBatchCreateWorkspaces + 1},
		{NamePrefix: "browser", Namespace: "team-a", Count: 1, StartIndex: -1},
	} {
		_, err := manager.BatchCreate(context.Background(), BatchCreateWorkspaceRequest{
			Metadata: metadata,
			Spec: kasmv1alpha1.KasmWorkspaceSpec{
				Image: kasmv1alpha1.ImageSpec{Repository: "example/chromium:latest"},
			},
		})
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("metadata=%#v error=%v", metadata, err)
		}
	}
}

func TestWorkspaceManagerRejectsInvalidCredentialInput(t *testing.T) {
	manager := newTestWorkspaceManager(newPlatformFakeClient(t), nil)
	for _, credentials := range []WorkspaceCredentialInput{
		{Mode: CredentialModeCustom},
		{Mode: CredentialModeCustom, Password: "short"},
		{Mode: CredentialModeCustom, Password: invalidCredentialWithControlCharacter()},
		{Mode: CredentialModeRandom, Password: unexpectedRandomModeCredential},
		{Mode: WorkspaceCredentialMode("Static"), Password: sharedTestCredential},
	} {
		_, err := manager.Create(context.Background(), CreateWorkspaceRequest{
			Metadata: WorkspaceMetadataInput{
				Name:      "browser-1",
				Namespace: "team-a",
			},
			Credentials: credentials,
			Spec: kasmv1alpha1.KasmWorkspaceSpec{
				Image: kasmv1alpha1.ImageSpec{Repository: "example/chromium:latest"},
			},
		})
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("credentials=%#v error=%v", credentials, err)
		}
	}
}

func invalidCredentialWithControlCharacter() string {
	return "contains" + "\n" + "newline"
}

func TestWorkspaceManagerListAppliesAllFilters(t *testing.T) {
	runningGPU := platformWorkspace("team-a", "gpu-browser")
	runningGPU.Status.Phase = kasmv1alpha1.WorkspacePhaseRunning
	runningGPU.Spec.Resources.GPU.Count = 1
	runningGPU.Spec.Access.Type = kasmv1alpha1.AccessTypeNodePort
	other := platformWorkspace("team-b", "cpu-browser")
	other.Status.Phase = kasmv1alpha1.WorkspacePhaseStopped
	other.Spec.Image.Repository = "example/firefox:latest"
	k8sClient := newPlatformFakeClient(t, runningGPU, other)
	manager := newTestWorkspaceManager(k8sClient, nil)

	items, err := manager.List(context.Background(), WorkspaceFilter{
		Namespace:  "team-a",
		Phase:      "Running",
		Image:      "chromium",
		AccessType: "NodePort",
		GPUOnly:    true,
	})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(items) != 1 || items[0].Name != "gpu-browser" {
		t.Fatalf("items = %#v", items)
	}
	all, err := manager.List(context.Background(), WorkspaceFilter{})
	if err != nil || len(all) != 2 {
		t.Fatalf("unfiltered List() items=%#v error=%v", all, err)
	}
}

func TestWorkspaceManagerStartStopRestartAndRebuild(t *testing.T) {
	workspace := platformWorkspace("team-a", "browser-1")
	pod := managedPod(workspace, "browser-1-abc")
	k8sClient := newPlatformFakeClient(t, workspace, pod)
	manager := newTestWorkspaceManager(k8sClient, nil)
	ctx := WithActor(context.Background(), "admin")

	if _, err := manager.Action(ctx, "team-a", "browser-1", ActionRequest{Action: "stop"}); err != nil {
		t.Fatalf("stop error = %v", err)
	}
	current := &kasmv1alpha1.KasmWorkspace{}
	if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(workspace), current); err != nil {
		t.Fatalf("get stopped workspace: %v", err)
	}
	if current.Spec.DesiredState != kasmv1alpha1.DesiredStateStopped {
		t.Fatalf("desired state = %q", current.Spec.DesiredState)
	}

	if _, err := manager.Action(ctx, "team-a", "browser-1", ActionRequest{Action: "start"}); err != nil {
		t.Fatalf("start error = %v", err)
	}
	if _, err := manager.Action(ctx, "team-a", "browser-1", ActionRequest{Action: "restart"}); err != nil {
		t.Fatalf("restart error = %v", err)
	}
	if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(workspace), current); err != nil {
		t.Fatalf("get restarted workspace: %v", err)
	}
	if current.Annotations[RestartedAtAnnotation] == "" {
		t.Fatalf("restart annotation missing: %#v", current.Annotations)
	}

	if _, err := manager.Action(ctx, "team-a", "browser-1", ActionRequest{Action: "rebuild"}); err != nil {
		t.Fatalf("rebuild error = %v", err)
	}
	if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(pod), &corev1.Pod{}); err == nil {
		t.Fatal("managed Pod was not deleted")
	}
}

func TestWorkspaceManagerCloneClearsAdoptionAndResetPassword(t *testing.T) {
	workspace := platformWorkspace("team-a", "browser-1")
	workspace.Spec.Adoption = &kasmv1alpha1.WorkspaceAdoption{
		Mode:                 "Deployment",
		SourceDeploymentName: "legacy-browser",
	}
	secret := builders.BuildSecret(workspace, "old-password")
	secret.StringData = nil
	secret.Data = map[string][]byte{
		"VNC_PW": []byte("old-password"),
		"OTHER":  []byte("preserved"),
	}
	namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-a"}}
	k8sClient := newPlatformFakeClient(t, namespace, workspace, secret)
	manager := newTestWorkspaceManager(k8sClient, nil)
	ctx := WithActor(context.Background(), "admin")

	result, err := manager.Action(ctx, "team-a", "browser-1", ActionRequest{
		Action:     "clone",
		TargetName: "browser-copy",
	})
	if err != nil {
		t.Fatalf("clone error = %v", err)
	}
	if result.Name != "browser-copy" {
		t.Fatalf("clone result = %#v", result)
	}
	clone := &kasmv1alpha1.KasmWorkspace{}
	if err := k8sClient.Get(ctx, types.NamespacedName{Namespace: "team-a", Name: "browser-copy"}, clone); err != nil {
		t.Fatalf("get clone: %v", err)
	}
	if clone.Spec.Adoption != nil || clone.Status.Phase != "" {
		t.Fatalf("clone retained runtime state: spec=%#v status=%#v", clone.Spec, clone.Status)
	}

	if _, err := manager.Action(ctx, "team-a", "browser-1", ActionRequest{Action: "reset-password"}); err != nil {
		t.Fatalf("reset-password error = %v", err)
	}
	updatedSecret := &corev1.Secret{}
	if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(secret), updatedSecret); err != nil {
		t.Fatalf("get updated Secret: %v", err)
	}
	if string(updatedSecret.Data["VNC_PW"]) != "new-random-password" ||
		string(updatedSecret.Data["OTHER"]) != "preserved" {
		t.Fatalf("secret data = %#v", updatedSecret.Data)
	}
	current := &kasmv1alpha1.KasmWorkspace{}
	if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(workspace), current); err != nil {
		t.Fatalf("get workspace: %v", err)
	}
	if current.Annotations[RestartedAtAnnotation] == "" {
		t.Fatalf("password reset did not restart workspace: %#v", current.Annotations)
	}
}

func TestWorkspaceManagerGetSortsEventsAndLogsManagedPod(t *testing.T) {
	workspace := platformWorkspace("team-a", "browser-1")
	workspace.UID = types.UID("workspace-uid")
	workspace.Spec.Storage.Enabled = true
	pod := managedPod(workspace, "browser-1-abc")
	service := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: workspace.Name, Namespace: workspace.Namespace},
	}
	pvc := builders.BuildPVC(workspace)
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: workspace.Name, Namespace: workspace.Namespace},
	}
	_ = deployment
	older := involvedEvent(workspace, "older", time.Date(2026, 6, 25, 1, 0, 0, 0, time.UTC))
	newer := involvedEvent(workspace, "newer", time.Date(2026, 6, 25, 2, 0, 0, 0, time.UTC))
	unrelated := involvedEvent(workspace, "unrelated", time.Date(2026, 6, 25, 3, 0, 0, 0, time.UTC))
	unrelated.InvolvedObject.UID = types.UID("other")
	reader := &fakePodLogReader{contents: "line one\nline two"}
	k8sClient := newPlatformFakeClient(t, workspace, pod, service, pvc, older, newer, unrelated)
	manager := newTestWorkspaceManager(k8sClient, reader)

	detail, err := manager.Get(context.Background(), "team-a", "browser-1")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if detail.Pod == nil || detail.Pod.Name != pod.Name ||
		detail.Service == nil ||
		detail.PVC == nil ||
		len(detail.Events) != 2 ||
		detail.Events[0].Name != "newer" {
		t.Fatalf("detail = %#v", detail)
	}
	logs, err := manager.Logs(context.Background(), "team-a", "browser-1", LogOptions{
		Container: "kasm",
		TailLines: 500,
	})
	if err != nil {
		t.Fatalf("Logs() error = %v", err)
	}
	if logs != reader.contents ||
		reader.namespace != "team-a" ||
		reader.pod != pod.Name ||
		reader.container != "kasm" ||
		reader.tailLines != 500 {
		t.Fatalf("log request = %#v logs=%q", reader, logs)
	}
}

func TestWorkspaceManagerRejectsUnmanagedPodAndInvalidInput(t *testing.T) {
	workspace := platformWorkspace("team-a", "browser-1")
	unmanaged := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "browser-1-foreign",
			Namespace: "team-a",
			Labels: map[string]string{
				builders.WorkspaceLabel: workspace.Name,
			},
		},
	}
	k8sClient := newPlatformFakeClient(t, workspace, unmanaged)
	manager := newTestWorkspaceManager(k8sClient, &fakePodLogReader{})

	_, err := manager.Logs(context.Background(), "team-a", "browser-1", LogOptions{
		Container: "kasm",
		TailLines: 500,
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Logs() error = %v", err)
	}
	_, err = manager.Create(context.Background(), CreateWorkspaceRequest{
		Metadata: WorkspaceMetadataInput{Name: "INVALID", Namespace: "team-a"},
		Spec:     kasmv1alpha1.KasmWorkspaceSpec{},
	})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("Create() invalid error = %v", err)
	}
}

func TestWorkspaceManagerUpdateDeleteAndCredentials(t *testing.T) {
	namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-a"}}
	workspace := platformWorkspace("team-a", "browser-1")
	workspace.Spec.Storage.Enabled = true
	workspace.Spec.Storage.Size = resource.MustParse("20Gi")
	pvc := builders.BuildPVC(workspace)
	secret := builders.BuildSecret(workspace, "current-password")
	secret.Data = map[string][]byte{"VNC_PW": []byte("current-password")}
	secret.StringData = nil
	k8sClient := newPlatformFakeClient(t, namespace, workspace, pvc, secret)
	manager := newTestWorkspaceManager(k8sClient, nil)
	ctx := WithRequestID(WithActor(context.Background(), "admin"), "request-123")

	credentials, err := manager.Credentials(ctx, "team-a", "browser-1")
	if err != nil {
		t.Fatalf("Credentials() error = %v", err)
	}
	if credentials.Username != "kasm_user" || credentials.Password != "current-password" {
		t.Fatalf("credentials = %#v", credentials)
	}

	shrunk := *workspace.Spec.DeepCopy()
	shrunk.Storage.Size = resource.MustParse("10Gi")
	if _, err := manager.Update(ctx, "team-a", "browser-1", UpdateWorkspaceRequest{
		Spec: shrunk,
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("shrink error = %v", err)
	}

	updatedSpec := *workspace.Spec.DeepCopy()
	updatedSpec.DisplayName = "Team Browser"
	updatedSpec.Storage.Size = resource.MustParse("30Gi")
	updated, err := manager.Update(ctx, "team-a", "browser-1", UpdateWorkspaceRequest{
		Spec: updatedSpec,
	})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if updated.Spec.DisplayName != "Team Browser" {
		t.Fatalf("updated workspace = %#v", updated.Spec)
	}

	if err := manager.Delete(ctx, "team-a", "browser-1"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(pvc), &corev1.PersistentVolumeClaim{}); err != nil {
		t.Fatalf("PVC was not retained: %v", err)
	}
	audits := &kasmv1alpha1.KasmAuditEventList{}
	if err := k8sClient.List(ctx, audits); err != nil {
		t.Fatalf("list audit events: %v", err)
	}
	if len(audits.Items) != 2 {
		t.Fatalf("audit event count = %d", len(audits.Items))
	}
	foundRequestID := false
	for _, audit := range audits.Items {
		if audit.Spec.RequestID == "request-123" {
			foundRequestID = true
		}
	}
	if !foundRequestID {
		t.Fatalf("request ID missing from audit events: %#v", audits.Items)
	}
}

func TestWorkspaceManagerConflictAndActionValidation(t *testing.T) {
	namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-a"}}
	workspace := platformWorkspace("team-a", "browser-1")
	k8sClient := newPlatformFakeClient(t, namespace, workspace)
	manager := newTestWorkspaceManager(k8sClient, nil)

	_, err := manager.Create(context.Background(), CreateWorkspaceRequest{
		Metadata: WorkspaceMetadataInput{Name: "browser-1", Namespace: "team-a"},
		Spec:     workspace.Spec,
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate create error = %v", err)
	}
	_, err = manager.Action(context.Background(), "team-a", "browser-1", ActionRequest{
		Action: "unsupported",
	})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("unsupported action error = %v", err)
	}
	_, err = manager.Action(context.Background(), "team-a", "browser-1", ActionRequest{
		Action: "clone",
	})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("clone validation error = %v", err)
	}
}

func TestWorkspaceManagerCreateRequiresNameAndNamespace(t *testing.T) {
	manager := newTestWorkspaceManager(newPlatformFakeClient(t), nil)
	for _, metadata := range []WorkspaceMetadataInput{
		{Namespace: "team-a"},
		{Name: "browser-1"},
	} {
		_, err := manager.Create(context.Background(), CreateWorkspaceRequest{
			Metadata: metadata,
			Spec: kasmv1alpha1.KasmWorkspaceSpec{
				Image: kasmv1alpha1.ImageSpec{Repository: "example/chromium:latest"},
			},
		})
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("metadata=%#v error=%v", metadata, err)
		}
	}
}

func TestWorkspaceManagerLogsValidateTailAndContainer(t *testing.T) {
	workspace := platformWorkspace("team-a", "browser-1")
	pod := managedPod(workspace, "browser-1-abc")
	manager := newTestWorkspaceManager(
		newPlatformFakeClient(t, workspace, pod),
		&fakePodLogReader{},
	)

	_, err := manager.Logs(context.Background(), "team-a", "browser-1", LogOptions{
		Container: "other",
		TailLines: 500,
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("container error = %v", err)
	}
	_, err = manager.Logs(context.Background(), "team-a", "browser-1", LogOptions{
		Container: "kasm",
		TailLines: 2001,
	})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("tail error = %v", err)
	}
}

func TestWorkspaceManagerCredentialsRejectsUnmanagedAndEmptySecrets(t *testing.T) {
	workspace := platformWorkspace("team-a", "browser-1")
	unmanaged := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      builders.CredentialsSecretName(workspace),
			Namespace: workspace.Namespace,
		},
		Data: map[string][]byte{"VNC_PW": []byte("password")},
	}
	manager := newTestWorkspaceManager(newPlatformFakeClient(t, workspace, unmanaged), nil)

	if _, err := manager.Credentials(
		context.Background(),
		"team-a",
		"browser-1",
	); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unmanaged secret error = %v", err)
	}

	spoofed := unmanaged.DeepCopy()
	spoofed.Labels = map[string]string{
		builders.ManagedByLabel: builders.ManagedByValue,
		builders.WorkspaceLabel: workspace.Name,
	}
	k8sClient := newPlatformFakeClient(t, workspace, spoofed)
	manager = newTestWorkspaceManager(k8sClient, nil)
	if _, err := manager.Credentials(
		context.Background(),
		"team-a",
		"browser-1",
	); !errors.Is(err, ErrForbidden) {
		t.Fatalf("spoofed secret error = %v", err)
	}

	empty := builders.BuildSecret(workspace, "")
	empty.Data = nil
	empty.StringData = nil
	k8sClient = newPlatformFakeClient(t, workspace, empty)
	manager = newTestWorkspaceManager(k8sClient, nil)
	if _, err := manager.Credentials(
		context.Background(),
		"team-a",
		"browser-1",
	); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty managed secret error = %v", err)
	}
}

func TestWorkspaceManagerRebuildWithoutPodAndDefaultGenerator(t *testing.T) {
	workspace := platformWorkspace("team-a", "browser-1")
	secret := builders.BuildSecret(workspace, "old-password")
	secret.Data = map[string][]byte{"VNC_PW": []byte("old-password")}
	secret.StringData = nil
	manager := newTestWorkspaceManager(newPlatformFakeClient(t, workspace, secret), nil)

	if _, err := manager.Action(
		context.Background(),
		"team-a",
		"browser-1",
		ActionRequest{Action: "rebuild"},
	); err != nil {
		t.Fatalf("rebuild without Pod error = %v", err)
	}
	manager.PasswordGenerator = nil
	if _, err := manager.Action(
		context.Background(),
		"team-a",
		"browser-1",
		ActionRequest{Action: "reset-password"},
	); err != nil {
		t.Fatalf("reset with default generator error = %v", err)
	}
}

func TestWorkspaceHelpersClassifyErrorsFiltersAndEventTimes(t *testing.T) {
	forbidden := apierrors.NewForbidden(
		schema.GroupResource{Group: "", Resource: "pods"},
		"browser-1",
		errors.New("denied"),
	)
	if !errors.Is(mapClientError(forbidden), ErrForbidden) {
		t.Fatalf("forbidden error was not classified")
	}
	if !errors.Is(
		mapClientError(apierrors.NewNotFound(schema.GroupResource{Resource: "pods"}, "missing")),
		ErrNotFound,
	) {
		t.Fatalf("not found error was not classified")
	}

	workspace := platformWorkspace("team-a", "browser-1")
	workspace.Status.Phase = kasmv1alpha1.WorkspacePhaseRunning
	if matchesWorkspaceFilter(workspace, WorkspaceFilter{Phase: "Stopped"}) ||
		matchesWorkspaceFilter(workspace, WorkspaceFilter{Image: "firefox"}) ||
		matchesWorkspaceFilter(workspace, WorkspaceFilter{AccessType: "Ingress"}) ||
		matchesWorkspaceFilter(workspace, WorkspaceFilter{GPUOnly: true}) {
		t.Fatal("workspace unexpectedly matched a rejecting filter")
	}

	eventWithMicroTime := corev1.Event{
		EventTime: metav1.NewMicroTime(time.Date(2026, 6, 25, 4, 0, 0, 0, time.UTC)),
	}
	if eventTime(eventWithMicroTime).Hour() != 4 {
		t.Fatalf("EventTime was not preferred")
	}
	eventWithCreation := corev1.Event{
		ObjectMeta: metav1.ObjectMeta{
			CreationTimestamp: metav1.NewTime(time.Date(2026, 6, 25, 5, 0, 0, 0, time.UTC)),
		},
	}
	if eventTime(eventWithCreation).Hour() != 5 {
		t.Fatalf("CreationTimestamp was not used")
	}

	manager := &WorkspaceManager{}
	if manager.now().IsZero() {
		t.Fatal("default clock returned zero time")
	}
}

func TestPodLogReaderFuncDelegates(t *testing.T) {
	called := false
	reader := PodLogReaderFunc(func(
		_ context.Context,
		namespace string,
		pod string,
		container string,
		tailLines int64,
	) (string, error) {
		called = true
		if namespace != "team-a" || pod != "browser-1" || container != "kasm" || tailLines != 50 {
			t.Fatalf("log arguments = %s %s %s %d", namespace, pod, container, tailLines)
		}
		return "logs", nil
	})

	logs, err := reader.Read(context.Background(), "team-a", "browser-1", "kasm", 50)
	if err != nil || logs != "logs" || !called {
		t.Fatalf("Read() logs=%q called=%t error=%v", logs, called, err)
	}
}

type fakePodLogReader struct {
	contents  string
	namespace string
	pod       string
	container string
	tailLines int64
}

func (reader *fakePodLogReader) Read(
	_ context.Context,
	namespace string,
	pod string,
	container string,
	tailLines int64,
) (string, error) {
	reader.namespace = namespace
	reader.pod = pod
	reader.container = container
	reader.tailLines = tailLines
	return reader.contents, nil
}

func newTestWorkspaceManager(k8sClient client.Client, reader PodLogReader) *WorkspaceManager {
	return &WorkspaceManager{
		Client:            k8sClient,
		PodLogs:           reader,
		Now:               func() time.Time { return time.Date(2026, 6, 25, 12, 0, 0, 0, time.UTC) },
		PasswordGenerator: func() (string, error) { return "new-random-password", nil },
	}
}

func newPlatformFakeClient(t *testing.T, objects ...client.Object) client.Client {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatalf("add core scheme: %v", err)
	}
	if err := appsv1.AddToScheme(scheme); err != nil {
		t.Fatalf("add apps scheme: %v", err)
	}
	if err := networkingv1.AddToScheme(scheme); err != nil {
		t.Fatalf("add networking scheme: %v", err)
	}
	if err := nodev1.AddToScheme(scheme); err != nil {
		t.Fatalf("add node scheme: %v", err)
	}
	if err := storagev1.AddToScheme(scheme); err != nil {
		t.Fatalf("add storage scheme: %v", err)
	}
	if err := kasmv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatalf("add Kasm scheme: %v", err)
	}
	return fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&kasmv1alpha1.KasmWorkspace{}).
		WithObjects(objects...).
		Build()
}

func platformWorkspace(namespace, name string) *kasmv1alpha1.KasmWorkspace {
	workspace := &kasmv1alpha1.KasmWorkspace{
		TypeMeta: metav1.TypeMeta{
			APIVersion: kasmv1alpha1.GroupVersion.String(),
			Kind:       "KasmWorkspace",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
			UID:       types.UID(name + "-uid"),
		},
		Spec: kasmv1alpha1.KasmWorkspaceSpec{
			Image: kasmv1alpha1.ImageSpec{Repository: "example/chromium:latest"},
		},
	}
	workspace.ApplyDefaults()
	return workspace
}

func secretPassword(secret *corev1.Secret) string {
	if len(secret.Data["VNC_PW"]) > 0 {
		return string(secret.Data["VNC_PW"])
	}
	return secret.StringData["VNC_PW"]
}

func managedPod(workspace *kasmv1alpha1.KasmWorkspace, name string) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: workspace.Namespace,
			Labels: map[string]string{
				builders.ManagedByLabel: builders.ManagedByValue,
				builders.WorkspaceLabel: workspace.Name,
			},
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Name: "kasm"}},
		},
	}
}

func involvedEvent(
	workspace *kasmv1alpha1.KasmWorkspace,
	name string,
	created time.Time,
) *corev1.Event {
	return &corev1.Event{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: workspace.Namespace,
		},
		InvolvedObject: corev1.ObjectReference{
			UID: workspace.UID,
		},
		LastTimestamp: metav1.NewTime(created),
		Message:       strings.ToUpper(name),
	}
}
