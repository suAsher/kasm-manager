package server

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/platform"
)

type operationsHandler struct {
	service platform.OperationsService
	// managerNamespace is hidden from the picker; empty means nothing is hidden.
	managerNamespace string
}

func (handler operationsHandler) listTemplates(
	writer http.ResponseWriter,
	request *http.Request,
) {
	templates, err := handler.service.ListTemplates(request.Context())
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, templates)
}

func (handler operationsHandler) createTemplate(
	writer http.ResponseWriter,
	request *http.Request,
) {
	var payload platform.TemplateRequest
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "Invalid template request")
		return
	}
	template, err := handler.service.CreateTemplate(request.Context(), payload)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusCreated, template)
}

func (handler operationsHandler) updateTemplate(
	writer http.ResponseWriter,
	request *http.Request,
) {
	var payload platform.TemplateRequest
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "Invalid template update")
		return
	}
	template, err := handler.service.UpdateTemplate(
		request.Context(),
		chi.URLParam(request, "name"),
		payload,
	)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, template)
}

func (handler operationsHandler) deleteTemplate(
	writer http.ResponseWriter,
	request *http.Request,
) {
	name := chi.URLParam(request, "name")
	if err := handler.service.DeleteTemplate(request.Context(), name); err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, map[string]string{"name": name})
}

func (handler operationsHandler) listVolumes(
	writer http.ResponseWriter,
	request *http.Request,
) {
	volumes, err := handler.service.ListVolumes(
		request.Context(),
		request.URL.Query().Get("namespace"),
	)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, volumes)
}

func (handler operationsHandler) resizeVolume(
	writer http.ResponseWriter,
	request *http.Request,
) {
	var payload platform.VolumeResizeRequest
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "Invalid volume resize request")
		return
	}
	volume, err := handler.service.ResizeVolume(
		request.Context(),
		chi.URLParam(request, "namespace"),
		chi.URLParam(request, "name"),
		payload.Size,
	)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, volume)
}

func (handler operationsHandler) deleteVolume(
	writer http.ResponseWriter,
	request *http.Request,
) {
	var payload platform.VolumeDeleteRequest
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "Invalid volume delete request")
		return
	}
	namespace := chi.URLParam(request, "namespace")
	name := chi.URLParam(request, "name")
	if err := handler.service.DeleteVolume(
		request.Context(),
		namespace,
		name,
		payload.ConfirmName,
	); err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, map[string]string{
		"namespace": namespace,
		"name":      name,
	})
}

func (handler operationsHandler) discovery(
	writer http.ResponseWriter,
	request *http.Request,
) {
	results, err := handler.service.Discover(
		request.Context(),
		request.URL.Query().Get("namespace"),
	)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, results)
}

func (handler operationsHandler) adoptionPlan(
	writer http.ResponseWriter,
	request *http.Request,
) {
	var payload platform.AdoptionRequest
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "Invalid adoption request")
		return
	}
	plan, err := handler.service.AdoptionPlan(request.Context(), payload)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, plan)
}

func (handler operationsHandler) namespaces(
	writer http.ResponseWriter,
	request *http.Request,
) {
	namespaces, err := handler.service.ListNamespaces(request.Context())
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, withoutNamespace(namespaces, handler.managerNamespace))
}

// withoutNamespace drops the manager's own namespace from the list offered for
// new workspaces. It holds the signing key, the admin credentials and every
// session lease; a desktop has no business there, and the only reason it ever
// appeared in the picker is that it is a namespace like any other.
func withoutNamespace(
	namespaces []platform.NamespaceSummary,
	excluded string,
) []platform.NamespaceSummary {
	if excluded == "" {
		return namespaces
	}
	kept := make([]platform.NamespaceSummary, 0, len(namespaces))
	for _, namespace := range namespaces {
		if namespace.Name == excluded {
			continue
		}
		kept = append(kept, namespace)
	}
	return kept
}

func (handler operationsHandler) capabilities(
	writer http.ResponseWriter,
	request *http.Request,
) {
	capabilities, err := handler.service.Capabilities(request.Context())
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, capabilities)
}

// nodeAlerts reports node-level trouble to the console. Read-only and cheap: it
// is polled by every open console tab.
func (handler operationsHandler) nodeAlerts(
	writer http.ResponseWriter,
	request *http.Request,
) {
	alerts, err := handler.service.NodeAlerts(request.Context())
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	setNoStore(writer)
	writeSuccess(writer, http.StatusOK, alerts)
}

func (handler operationsHandler) getSettings(
	writer http.ResponseWriter,
	request *http.Request,
) {
	settings, err := handler.service.GetSettings(request.Context())
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, settings)
}

func (handler operationsHandler) updateSettings(
	writer http.ResponseWriter,
	request *http.Request,
) {
	var payload kasmv1alpha1.KasmClusterConfigSpec
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		writeError(writer, http.StatusBadRequest, "INVALID_REQUEST", "Invalid settings request")
		return
	}
	settings, err := handler.service.UpdateSettings(request.Context(), payload)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, settings)
}

func (handler operationsHandler) auditEvents(
	writer http.ResponseWriter,
	request *http.Request,
) {
	limit := 50
	if rawLimit := request.URL.Query().Get("limit"); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > 200 {
			writeError(writer, http.StatusBadRequest, "INVALID_LIMIT", "limit must be between 1 and 200")
			return
		}
		limit = parsed
	}
	events, err := handler.service.ListAuditEvents(request.Context(), limit)
	if err != nil {
		writePlatformError(writer, err)
		return
	}
	writeSuccess(writer, http.StatusOK, events)
}
