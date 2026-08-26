package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/builders"
	"wellspiking.ai/platform/kasm-manager/internal/platform"
)

type workspaceHandler struct {
	sessions            DesktopSessionLister
	service             platform.WorkspaceService
	permissionInitImage string
}

func (handler workspaceHandler) list(writer http.ResponseWriter, request *http.Request) {
	filter := platform.WorkspaceFilter{
		Namespace:  request.URL.Query().Get("namespace"),
		Phase:      request.URL.Query().Get("phase"),
		Image:      request.URL.Query().Get("image"),
		AccessType: request.URL.Query().Get("accessType"),
	}
	if rawGPU := request.URL.Query().Get("gpu"); rawGPU != "" {
		gpuOnly, err := strconv.ParseBool(rawGPU)
		if err != nil {
			writeError(writer, http.StatusBadRequest, "INVALID_FILTER", "gpu must be true or false")
			return
		}
		filter.GPUOnly = gpuOnly
	}
	workspaces, err := handler.service.List(request.Context(), filter)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	handler.attachSessions(request, workspaces)
	writeSuccess(writer, http.StatusOK, workspaces)
}

// attachSessions annotates the listing with live desktop occupancy.
//
// Occupancy is read in one call rather than per workspace so that a hundred
// desktops stay a single round trip, and a failure is swallowed: not knowing
// who is connected is a missing column, not a reason to fail the page.
func (handler workspaceHandler) attachSessions(
	request *http.Request,
	workspaces []platform.WorkspaceSummary,
) {
	if handler.sessions == nil || len(workspaces) == 0 {
		return
	}
	sessions, err := handler.sessions.List(request.Context())
	if err != nil {
		return
	}
	for index := range workspaces {
		key := workspaces[index].Namespace + "/" + workspaces[index].Name
		session, ok := sessions[key]
		if !ok {
			continue
		}
		workspaces[index].Session = &platform.WorkspaceSessionView{
			Active:    true,
			StartedAt: session.StartedAt,
			LastSeen:  session.RenewedAt,
		}
	}
}

func (handler workspaceHandler) create(writer http.ResponseWriter, request *http.Request) {
	var payload platform.CreateWorkspaceRequest
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "Invalid workspace request")
		return
	}
	workspace, err := handler.service.Create(request.Context(), payload)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusAccepted, workspace)
}

func (handler workspaceHandler) batchCreate(writer http.ResponseWriter, request *http.Request) {
	var payload platform.BatchCreateWorkspaceRequest
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "Invalid batch workspace request")
		return
	}
	result, err := handler.service.BatchCreate(request.Context(), payload)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusAccepted, result)
}

func (handler workspaceHandler) preview(writer http.ResponseWriter, request *http.Request) {
	var payload platform.CreateWorkspaceRequest
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "Invalid workspace request")
		return
	}
	workspace := &kasmv1alpha1.KasmWorkspace{
		TypeMeta: metav1.TypeMeta{
			APIVersion: kasmv1alpha1.GroupVersion.String(),
			Kind:       "KasmWorkspace",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      payload.Metadata.Name,
			Namespace: payload.Metadata.Namespace,
		},
		Spec: payload.Spec,
	}
	workspace.ApplyDefaults()
	if err := kasmv1alpha1.ValidateWorkspace(workspace, kasmv1alpha1.DefaultLimits()); err != nil {
		writeError(writer, http.StatusUnprocessableEntity, "INVALID_INPUT", "Invalid input")
		return
	}
	if _, err := platform.NormalizeWorkspaceCredentials(payload.Credentials); err != nil {
		writeError(writer, http.StatusUnprocessableEntity, "INVALID_INPUT", "Invalid input")
		return
	}
	rendered, err := renderWorkspacePreview(workspace, handler.permissionInitImage)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "PREVIEW_ERROR", "Could not render preview")
		return
	}
	writeSuccess(writer, http.StatusOK, map[string]string{"yaml": rendered})
}

func (handler workspaceHandler) get(writer http.ResponseWriter, request *http.Request) {
	detail, err := handler.service.Get(
		request.Context(),
		chi.URLParam(request, "namespace"),
		chi.URLParam(request, "name"),
	)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, detail)
}

func (handler workspaceHandler) update(writer http.ResponseWriter, request *http.Request) {
	var payload platform.UpdateWorkspaceRequest
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "Invalid workspace update")
		return
	}
	workspace, err := handler.service.Update(
		request.Context(),
		chi.URLParam(request, "namespace"),
		chi.URLParam(request, "name"),
		payload,
	)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, workspace)
}

func (handler workspaceHandler) delete(writer http.ResponseWriter, request *http.Request) {
	namespace := chi.URLParam(request, "namespace")
	name := chi.URLParam(request, "name")
	if err := handler.service.Delete(request.Context(), namespace, name); err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, map[string]any{
		"namespace":   namespace,
		"name":        name,
		"pvcRetained": true,
	})
}

func (handler workspaceHandler) action(writer http.ResponseWriter, request *http.Request) {
	action := chi.URLParam(request, "action")
	if !allowedAction(action) {
		writeError(writer, http.StatusBadRequest, "INVALID_ACTION", "Unsupported workspace action")
		return
	}
	payload := platform.ActionRequest{Action: action}
	if request.Body != nil && request.ContentLength != 0 {
		if err := decodeJSONBody(writer, request, &payload); err != nil {
			writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "Invalid action request")
			return
		}
		payload.Action = action
	}
	result, err := handler.service.Action(
		request.Context(),
		chi.URLParam(request, "namespace"),
		chi.URLParam(request, "name"),
		payload,
	)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, result)
}

func (handler workspaceHandler) credentials(writer http.ResponseWriter, request *http.Request) {
	setNoStore(writer)
	credentials, err := handler.service.Credentials(
		request.Context(),
		chi.URLParam(request, "namespace"),
		chi.URLParam(request, "name"),
	)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, credentials)
}

func (handler workspaceHandler) logs(writer http.ResponseWriter, request *http.Request) {
	tailLines := int64(500)
	if rawTail := request.URL.Query().Get("tail"); rawTail != "" {
		parsed, err := strconv.ParseInt(rawTail, 10, 64)
		if err != nil || parsed < 1 || parsed > 2000 {
			writeError(writer, http.StatusBadRequest, "INVALID_TAIL", "tail must be between 1 and 2000")
			return
		}
		tailLines = parsed
	}
	container := request.URL.Query().Get("container")
	if container == "" {
		container = "kasm"
	}
	logs, err := handler.service.Logs(
		request.Context(),
		chi.URLParam(request, "namespace"),
		chi.URLParam(request, "name"),
		platform.LogOptions{Container: container, TailLines: tailLines},
	)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, map[string]string{"logs": logs})
}

func renderWorkspacePreview(
	workspace *kasmv1alpha1.KasmWorkspace,
	permissionInitImage string,
) (string, error) {
	credentialName := builders.CredentialsSecretName(workspace)
	claimName := ""
	if workspace.Spec.Storage.Enabled {
		claimName = builders.DataClaimName(workspace)
	}
	objects := []any{
		workspace,
		builders.BuildSecret(workspace, "[REDACTED]"),
	}
	if claim := builders.BuildPVC(workspace); claim != nil {
		objects = append(objects, claim)
	}
	objects = append(
		objects,
		builders.BuildDeploymentWithOptions(
			workspace,
			credentialName,
			claimName,
			builders.DeploymentOptions{PermissionImage: permissionInitImage},
		),
		builders.BuildService(workspace),
	)
	if ingress := builders.BuildIngress(workspace, workspace.Name); ingress != nil {
		objects = append(objects, ingress)
	}

	documents := make([]string, 0, len(objects))
	for _, object := range objects {
		object = withPreviewTypeMeta(object)
		rendered, err := yaml.Marshal(object)
		if err != nil {
			return "", err
		}
		documents = append(documents, strings.TrimSpace(string(rendered)))
	}
	return strings.Join(documents, "\n---\n") + "\n", nil
}

func withPreviewTypeMeta(object any) any {
	switch typed := object.(type) {
	case *corev1.Secret:
		typed.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"}
	case *corev1.PersistentVolumeClaim:
		typed.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "PersistentVolumeClaim"}
	case *corev1.Service:
		typed.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Service"}
	case *appsv1.Deployment:
		typed.TypeMeta = metav1.TypeMeta{APIVersion: "apps/v1", Kind: "Deployment"}
	case *networkingv1.Ingress:
		typed.TypeMeta = metav1.TypeMeta{APIVersion: "networking.k8s.io/v1", Kind: "Ingress"}
	}
	return object
}

func allowedAction(action string) bool {
	switch action {
	case "start", "stop", "restart", "rebuild", "clone", "reset-password":
		return true
	default:
		return false
	}
}

func decodeJSONBody(writer http.ResponseWriter, request *http.Request, target any) error {
	if !isJSON(request.Header.Get("Content-Type")) {
		return errors.New("Content-Type must be application/json")
	}
	request.Body = http.MaxBytesReader(writer, request.Body, 1<<20)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain one JSON value")
	}
	return nil
}

func writePlatformError(writer http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, platform.ErrNotFound):
		writeError(writer, http.StatusNotFound, "NOT_FOUND", "Resource not found")
	case errors.Is(err, platform.ErrConflict):
		writeError(writer, http.StatusConflict, "CONFLICT", "Resource conflict")
	case errors.Is(err, platform.ErrForbidden):
		writeError(writer, http.StatusForbidden, "FORBIDDEN", "Operation is forbidden")
	case errors.Is(err, platform.ErrInvalid):
		writeError(writer, http.StatusUnprocessableEntity, "INVALID_INPUT", "Invalid input")
	default:
		writeError(
			writer,
			http.StatusInternalServerError,
			"INTERNAL_ERROR",
			"An internal error occurred",
		)
	}
}
