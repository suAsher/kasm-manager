package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/discovery"
	"wellspiking.ai/platform/kasm-manager/internal/platform"
	"wellspiking.ai/platform/kasm-manager/internal/security"
)

func TestOperationsRoutesExposeClusterResources(t *testing.T) {
	operations := &fakeOperationsService{
		templates: []kasmv1alpha1.KasmImageTemplate{{
			ObjectMeta: metav1.ObjectMeta{Name: "chromium"},
		}},
		volumes: []corev1.PersistentVolumeClaim{{
			ObjectMeta: metav1.ObjectMeta{Name: "browser-data", Namespace: "team-a"},
		}},
		discovery:  []discovery.ScanResult{{Candidate: true}},
		namespaces: []platform.NamespaceSummary{{Name: "team-a"}},
		capabilities: &platform.ClusterCapabilities{
			GPUResourceName: "nvidia.com/gpu",
		},
		settings: &kasmv1alpha1.KasmClusterConfig{
			ObjectMeta: metav1.ObjectMeta{Name: "cluster"},
		},
		audits: []kasmv1alpha1.KasmAuditEvent{{
			ObjectMeta: metav1.ObjectMeta{Name: "audit-1"},
		}},
	}
	router := testOperationsRouter(t, operations)
	paths := []string{
		"/api/templates",
		"/api/volumes?namespace=team-a",
		"/api/discovery?namespace=team-a",
		"/api/namespaces",
		"/api/cluster/capabilities",
		"/api/settings",
		"/api/audit-events?limit=20",
	}

	for _, path := range paths {
		request := authenticatedWorkspaceRequest(t, router, http.MethodGet, path, "", false)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d body=%s", path, recorder.Code, recorder.Body.String())
		}
	}
	if operations.volumeNamespace != "team-a" ||
		operations.discoveryNamespace != "team-a" ||
		operations.auditLimit != 20 {
		t.Fatalf("filters = %#v", operations)
	}
}

func TestOperationsRoutesMutateWithCSRF(t *testing.T) {
	operations := &fakeOperationsService{}
	router := testOperationsRouter(t, operations)
	cases := []struct {
		method string
		path   string
		body   string
	}{
		{
			method: http.MethodPost,
			path:   "/api/templates",
			body:   `{"name":"chromium","spec":{"image":{"repository":"kasmweb/chromium:1.0"}}}`,
		},
		{
			method: http.MethodPatch,
			path:   "/api/templates/chromium",
			body:   `{"spec":{"image":{"repository":"kasmweb/chromium:2.0"}}}`,
		},
		{
			method: http.MethodDelete,
			path:   "/api/templates/chromium",
		},
		{
			method: http.MethodPatch,
			path:   "/api/volumes/team-a/browser-data",
			body:   `{"size":"30Gi"}`,
		},
		{
			method: http.MethodDelete,
			path:   "/api/volumes/team-a/browser-data",
			body:   `{"confirmName":"browser-data"}`,
		},
		{
			method: http.MethodPatch,
			path:   "/api/settings",
			body:   `{"defaultStorageClass":"ebs-ssd","nodePortMin":30000,"nodePortMax":32767}`,
		},
		{
			method: http.MethodPost,
			path:   "/api/discovery/adopt",
			body:   `{"namespace":"team-a","deployment":"browser","targetName":"browser"}`,
		},
	}

	for _, testCase := range cases {
		request := authenticatedWorkspaceRequest(
			t,
			router,
			testCase.method,
			testCase.path,
			testCase.body,
			true,
		)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code < 200 || recorder.Code >= 300 {
			t.Fatalf("%s %s status=%d body=%s", testCase.method, testCase.path, recorder.Code, recorder.Body.String())
		}
	}
	if operations.createdTemplate.Name != "chromium" ||
		operations.updatedTemplateName != "chromium" ||
		operations.deletedTemplateName != "chromium" ||
		operations.resizeSize.Cmp(resource.MustParse("30Gi")) != 0 ||
		operations.deleteConfirm != "browser-data" ||
		operations.adoption.TargetName != "browser" {
		t.Fatalf("operations = %#v", operations)
	}
}

func TestOperationsRoutesRejectMalformedWritesAndInvalidAuditLimit(t *testing.T) {
	operations := &fakeOperationsService{}
	router := testOperationsRouter(t, operations)
	writes := []struct {
		method string
		path   string
	}{
		{method: http.MethodPost, path: "/api/templates"},
		{method: http.MethodPatch, path: "/api/templates/chromium"},
		{method: http.MethodPatch, path: "/api/volumes/team-a/browser-data"},
		{method: http.MethodDelete, path: "/api/volumes/team-a/browser-data"},
		{method: http.MethodPatch, path: "/api/settings"},
		{method: http.MethodPost, path: "/api/discovery/adopt"},
	}
	for _, write := range writes {
		request := authenticatedWorkspaceRequest(
			t,
			router,
			write.method,
			write.path,
			`{"unexpected":`,
			true,
		)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("%s %s status=%d body=%s", write.method, write.path, recorder.Code, recorder.Body.String())
		}
	}

	request := authenticatedWorkspaceRequest(
		t,
		router,
		http.MethodGet,
		"/api/audit-events?limit=201",
		"",
		false,
	)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid audit limit status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

type fakeOperationsService struct {
	templates           []kasmv1alpha1.KasmImageTemplate
	volumes             []corev1.PersistentVolumeClaim
	discovery           []discovery.ScanResult
	namespaces          []platform.NamespaceSummary
	capabilities        *platform.ClusterCapabilities
	nodeAlerts          []platform.NodeAlert
	nodeAlertsErr       error
	settings            *kasmv1alpha1.KasmClusterConfig
	audits              []kasmv1alpha1.KasmAuditEvent
	createdTemplate     platform.TemplateRequest
	updatedTemplateName string
	deletedTemplateName string
	volumeNamespace     string
	discoveryNamespace  string
	auditLimit          int
	resizeSize          resource.Quantity
	deleteConfirm       string
	adoption            platform.AdoptionRequest
}

func (service *fakeOperationsService) ListTemplates(
	context.Context,
) ([]kasmv1alpha1.KasmImageTemplate, error) {
	return service.templates, nil
}

func (service *fakeOperationsService) CreateTemplate(
	_ context.Context,
	request platform.TemplateRequest,
) (*kasmv1alpha1.KasmImageTemplate, error) {
	service.createdTemplate = request
	return &kasmv1alpha1.KasmImageTemplate{
		ObjectMeta: metav1.ObjectMeta{Name: request.Name},
		Spec:       request.Spec,
	}, nil
}

func (service *fakeOperationsService) UpdateTemplate(
	_ context.Context,
	name string,
	request platform.TemplateRequest,
) (*kasmv1alpha1.KasmImageTemplate, error) {
	service.updatedTemplateName = name
	return &kasmv1alpha1.KasmImageTemplate{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec:       request.Spec,
	}, nil
}

func (service *fakeOperationsService) DeleteTemplate(
	_ context.Context,
	name string,
) error {
	service.deletedTemplateName = name
	return nil
}

func (service *fakeOperationsService) ListVolumes(
	_ context.Context,
	namespace string,
) ([]corev1.PersistentVolumeClaim, error) {
	service.volumeNamespace = namespace
	return service.volumes, nil
}

func (service *fakeOperationsService) ResizeVolume(
	_ context.Context,
	_ string,
	_ string,
	size resource.Quantity,
) (*corev1.PersistentVolumeClaim, error) {
	service.resizeSize = size
	return &corev1.PersistentVolumeClaim{}, nil
}

func (service *fakeOperationsService) DeleteVolume(
	_ context.Context,
	_ string,
	_ string,
	confirmName string,
) error {
	service.deleteConfirm = confirmName
	return nil
}

func (service *fakeOperationsService) Discover(
	_ context.Context,
	namespace string,
) ([]discovery.ScanResult, error) {
	service.discoveryNamespace = namespace
	return service.discovery, nil
}

func (service *fakeOperationsService) AdoptionPlan(
	_ context.Context,
	request platform.AdoptionRequest,
) (*discovery.AdoptionPlan, error) {
	service.adoption = request
	return &discovery.AdoptionPlan{}, nil
}

func (service *fakeOperationsService) ListNamespaces(
	context.Context,
) ([]platform.NamespaceSummary, error) {
	return service.namespaces, nil
}

func (service *fakeOperationsService) Capabilities(
	context.Context,
) (*platform.ClusterCapabilities, error) {
	return service.capabilities, nil
}

func (service *fakeOperationsService) NodeAlerts(
	context.Context,
) ([]platform.NodeAlert, error) {
	return service.nodeAlerts, service.nodeAlertsErr
}

func (service *fakeOperationsService) GetSettings(
	context.Context,
) (*kasmv1alpha1.KasmClusterConfig, error) {
	return service.settings, nil
}

func (service *fakeOperationsService) UpdateSettings(
	_ context.Context,
	spec kasmv1alpha1.KasmClusterConfigSpec,
) (*kasmv1alpha1.KasmClusterConfig, error) {
	return &kasmv1alpha1.KasmClusterConfig{Spec: spec}, nil
}

func (service *fakeOperationsService) ListAuditEvents(
	_ context.Context,
	limit int,
) ([]kasmv1alpha1.KasmAuditEvent, error) {
	service.auditLimit = limit
	return service.audits, nil
}

func testOperationsRouter(
	t *testing.T,
	operations platform.OperationsService,
	options ...func(*Config),
) http.Handler {
	t.Helper()
	config := testServerConfig(t)
	config.Operations = operations
	for _, option := range options {
		option(&config)
	}
	router, err := NewRouter(config)
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}
	return router
}

func testServerConfig(t *testing.T) Config {
	t.Helper()
	passwordHash, err := security.HashPassword("correct-password")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	return Config{
		AdminUsername: "admin",
		PasswordHash:  passwordHash,
		Sessions: security.NewSessionManager(
			[]byte("01234567890123456789012345678901"),
			15*time.Minute,
			8*time.Hour,
			time.Now,
		),
		CSRF: security.NewCSRFManager([]byte("abcdefghijklmnopqrstuvwxyz123456")),
		LoginLimiter: security.NewLoginLimiter(
			5,
			15*time.Minute,
			15*time.Minute,
			time.Now,
		),
	}
}

func TestNamespacePickerHidesTheManagersOwnNamespace(t *testing.T) {
	// Arrange: it holds the signing key, the admin credentials and every session
	// lease. It shows up in the picker only because it is a namespace like any
	// other, and nobody choosing from a dropdown means to put a desktop there.
	operations := &fakeOperationsService{
		namespaces: []platform.NamespaceSummary{
			{Name: "default"},
			{Name: "kasm-manager-system"},
			{Name: "team-a"},
		},
	}
	router := testOperationsRouter(t, operations, func(config *Config) {
		config.ManagerNamespace = "kasm-manager-system"
	})

	// Act
	request := authenticatedWorkspaceRequest(t, router, http.MethodGet, "/api/namespaces", "", false)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	body := recorder.Body.String()

	// Assert
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if strings.Contains(body, "kasm-manager-system") {
		t.Fatalf("the manager's own namespace was offered for new desktops: %s", body)
	}
	for _, wanted := range []string{"default", "team-a"} {
		if !strings.Contains(body, wanted) {
			t.Fatalf("namespace %q disappeared from the picker: %s", wanted, body)
		}
	}
}
