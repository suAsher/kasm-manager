package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/platform"
	"wellspiking.ai/platform/kasm-manager/internal/security"
)

func TestCreateWorkspaceReturnsAcceptedEnvelope(t *testing.T) {
	service := &fakeWorkspaceService{}
	router := testWorkspaceRouter(t, service)
	body := `{
	  "metadata":{"name":"browser-1","namespace":"team-a"},
	  "spec":{
	    "image":{"repository":"harbor.wellspiking.ai/hub/kasmweb/chromium@sha256:511af8e5f326e6eac84e7659a0bca831762d4f1a4effa3d60cd1d72ffe7a3af2"},
	    "resources":{"cpuRequest":"500m","cpuLimit":"2","memoryRequest":"1Gi","memoryLimit":"4Gi","gpu":{"count":0}},
	    "storage":{"enabled":true,"storageClassName":"ebs-ssd","size":"20Gi"},
	    "access":{"type":"NodePort","port":6901},
	    "healthMode":"Compatible",
	    "podOptions":{"shmSize":"1Gi","homeMountPath":"/home/kasm-user"}
	  }
	}`

	request := authenticatedWorkspaceRequest(
		t,
		router,
		http.MethodPost,
		"/api/workspaces",
		body,
		true,
	)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if service.created.Metadata.Name != "browser-1" ||
		service.created.Metadata.Namespace != "team-a" {
		t.Fatalf("create request = %#v", service.created)
	}
	if !bytes.Contains(recorder.Body.Bytes(), []byte(`"success":true`)) ||
		!bytes.Contains(recorder.Body.Bytes(), []byte(`"name":"browser-1"`)) {
		t.Fatalf("response = %s", recorder.Body.String())
	}
}

func TestWorkspaceListPassesFilters(t *testing.T) {
	service := &fakeWorkspaceService{
		list: []platform.WorkspaceSummary{{
			Namespace:  "team-a",
			Name:       "browser-1",
			Image:      "example/chromium:latest",
			Phase:      kasmv1alpha1.WorkspacePhaseRunning,
			AccessType: kasmv1alpha1.AccessTypeNodePort,
		}},
	}
	router := testWorkspaceRouter(t, service)

	request := authenticatedWorkspaceRequest(
		t,
		router,
		http.MethodGet,
		"/api/workspaces?namespace=team-a&phase=Running&gpu=true&accessType=NodePort",
		"",
		false,
	)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if service.filter.Namespace != "team-a" ||
		service.filter.Phase != "Running" ||
		!service.filter.GPUOnly ||
		service.filter.AccessType != "NodePort" {
		t.Fatalf("filter = %#v", service.filter)
	}
}

func TestWorkspacePreviewRendersRedactedYAML(t *testing.T) {
	service := &fakeWorkspaceService{}
	router := testWorkspaceRouter(t, service)
	body := `{
	  "metadata":{"name":"browser-1","namespace":"team-a"},
	  "spec":{
	    "image":{"repository":"kasmweb/chromium:1.16.0"},
	    "resources":{"cpuRequest":"500m","cpuLimit":"2","memoryRequest":"1Gi","memoryLimit":"4Gi","gpu":{"count":0}},
	    "storage":{"enabled":true,"storageClassName":"ebs-ssd","size":"20Gi"},
	    "access":{"type":"NodePort","port":6901},
	    "healthMode":"Compatible",
	    "podOptions":{"shmSize":"1Gi","homeMountPath":"/home/kasm-user"}
	  }
	}`
	request := authenticatedWorkspaceRequest(
		t,
		router,
		http.MethodPost,
		"/api/workspaces/preview",
		body,
		true,
	)
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	for _, fragment := range []string{
		"kind: KasmWorkspace",
		"kind: Secret",
		"kind: PersistentVolumeClaim",
		"kind: Deployment",
		"kind: Service",
		"[REDACTED]",
	} {
		if !bytes.Contains(recorder.Body.Bytes(), []byte(fragment)) {
			t.Fatalf("preview missing %q: %s", fragment, recorder.Body.String())
		}
	}
	if bytes.Contains(recorder.Body.Bytes(), []byte("generated")) {
		t.Fatalf("preview leaked generated credential material: %s", recorder.Body.String())
	}
}

func TestWorkspaceActionUsesNamedActionRoute(t *testing.T) {
	service := &fakeWorkspaceService{}
	router := testWorkspaceRouter(t, service)
	request := authenticatedWorkspaceRequest(
		t,
		router,
		http.MethodPost,
		"/api/workspaces/team-a/browser-1/actions/stop",
		`{}`,
		true,
	)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if service.action.Action != "stop" ||
		service.actionNamespace != "team-a" ||
		service.actionName != "browser-1" {
		t.Fatalf(
			"action = %#v target=%s/%s",
			service.action,
			service.actionNamespace,
			service.actionName,
		)
	}
}

func TestCredentialsResponseIsNeverCached(t *testing.T) {
	service := &fakeWorkspaceService{
		credentials: platform.WorkspaceCredentials{
			Username: "kasm_user",
		},
	}
	router := testWorkspaceRouter(t, service)
	request := authenticatedWorkspaceRequest(
		t,
		router,
		http.MethodGet,
		"/api/workspaces/team-a/browser-1/credentials",
		"",
		false,
	)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Cache-Control") != "no-store, private" {
		t.Fatalf("Cache-Control = %q", recorder.Header().Get("Cache-Control"))
	}
}

func TestWorkspaceWriteRequiresCSRF(t *testing.T) {
	service := &fakeWorkspaceService{}
	router := testWorkspaceRouter(t, service)
	sessionCookie, _, _ := loginAndCSRF(t, router)
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/workspaces",
		bytes.NewBufferString(`{"metadata":{"name":"browser-1","namespace":"team-a"},"spec":{}}`),
	)
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(sessionCookie)
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if service.createCalls != 0 {
		t.Fatalf("Create() calls = %d", service.createCalls)
	}
}

func TestWorkspaceInvalidInputReturnsStableCodeAndRequestID(t *testing.T) {
	service := &fakeWorkspaceService{
		createErr: errors.New("invalid input: image repository is invalid"),
	}
	service.createErr = fmt.Errorf("%w: image repository is invalid", platform.ErrInvalid)
	router := testWorkspaceRouter(t, service)
	request := authenticatedWorkspaceRequest(
		t,
		router,
		http.MethodPost,
		"/api/workspaces",
		`{"metadata":{"name":"browser-1","namespace":"team-a"},"spec":{}}`,
		true,
	)
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	requestID := recorder.Header().Get("X-Request-ID")
	if requestID == "" ||
		!bytes.Contains(recorder.Body.Bytes(), []byte(`"code":"INVALID_INPUT"`)) ||
		!bytes.Contains(recorder.Body.Bytes(), []byte(`"requestId":"`+requestID+`"`)) {
		t.Fatalf("headers=%v body=%s", recorder.Header(), recorder.Body.String())
	}
	if bytes.Contains(recorder.Body.Bytes(), []byte("image repository")) {
		t.Fatalf("validation internals leaked: %s", recorder.Body.String())
	}
}

func TestWorkspaceInternalErrorIsRedacted(t *testing.T) {
	service := &fakeWorkspaceService{
		listErr: errors.New("dial tcp 10.0.0.1:6443: secret backend failed"),
	}
	router := testWorkspaceRouter(t, service)
	request := authenticatedWorkspaceRequest(
		t,
		router,
		http.MethodGet,
		"/api/workspaces",
		"",
		false,
	)
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if bytes.Contains(recorder.Body.Bytes(), []byte("10.0.0.1")) ||
		bytes.Contains(recorder.Body.Bytes(), []byte("secret backend")) {
		t.Fatalf("internal error leaked: %s", recorder.Body.String())
	}
}

func TestWorkspaceReadUpdateDeleteAndLogsRoutes(t *testing.T) {
	service := &fakeWorkspaceService{}
	router := testWorkspaceRouter(t, service)
	cases := []struct {
		method   string
		path     string
		body     string
		withCSRF bool
	}{
		{method: http.MethodGet, path: "/api/workspaces/team-a/browser-1"},
		{
			method:   http.MethodPatch,
			path:     "/api/workspaces/team-a/browser-1",
			body:     `{"spec":{"image":{"repository":"example/chromium:latest"}}}`,
			withCSRF: true,
		},
		{
			method:   http.MethodDelete,
			path:     "/api/workspaces/team-a/browser-1",
			withCSRF: true,
		},
		{
			method: http.MethodGet,
			path:   "/api/workspaces/team-a/browser-1/logs?container=kasm&tail=20",
		},
	}

	for _, testCase := range cases {
		request := authenticatedWorkspaceRequest(
			t,
			router,
			testCase.method,
			testCase.path,
			testCase.body,
			testCase.withCSRF,
		)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s %s status=%d body=%s", testCase.method, testCase.path, recorder.Code, recorder.Body.String())
		}
	}
	if service.getNamespace != "team-a" ||
		service.getName != "browser-1" ||
		service.updateNamespace != "team-a" ||
		service.updateName != "browser-1" ||
		service.deleteNamespace != "team-a" ||
		service.deleteName != "browser-1" {
		t.Fatalf("service targets = %#v", service)
	}
	if service.logOptions.Container != "kasm" || service.logOptions.TailLines != 20 {
		t.Fatalf("log options = %#v", service.logOptions)
	}
}

func TestWorkspaceHandlersRejectInvalidActionFilterAndTail(t *testing.T) {
	service := &fakeWorkspaceService{}
	router := testWorkspaceRouter(t, service)
	cases := []struct {
		method   string
		path     string
		body     string
		withCSRF bool
	}{
		{method: http.MethodGet, path: "/api/workspaces?gpu=maybe"},
		{
			method:   http.MethodPost,
			path:     "/api/workspaces/team-a/browser-1/actions/destroy",
			body:     `{}`,
			withCSRF: true,
		},
		{method: http.MethodGet, path: "/api/workspaces/team-a/browser-1/logs?tail=5000"},
	}
	for _, testCase := range cases {
		request := authenticatedWorkspaceRequest(
			t,
			router,
			testCase.method,
			testCase.path,
			testCase.body,
			testCase.withCSRF,
		)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("%s status=%d body=%s", testCase.path, recorder.Code, recorder.Body.String())
		}
	}
}

type fakeWorkspaceService struct {
	created         platform.CreateWorkspaceRequest
	createCalls     int
	createErr       error
	filter          platform.WorkspaceFilter
	list            []platform.WorkspaceSummary
	listErr         error
	action          platform.ActionRequest
	actionNamespace string
	actionName      string
	credentials     platform.WorkspaceCredentials
	getNamespace    string
	getName         string
	updateNamespace string
	updateName      string
	deleteNamespace string
	deleteName      string
	logOptions      platform.LogOptions
}

func (service *fakeWorkspaceService) List(
	_ context.Context,
	filter platform.WorkspaceFilter,
) ([]platform.WorkspaceSummary, error) {
	service.filter = filter
	return service.list, service.listErr
}

func (service *fakeWorkspaceService) Create(
	_ context.Context,
	request platform.CreateWorkspaceRequest,
) (*kasmv1alpha1.KasmWorkspace, error) {
	service.createCalls++
	service.created = request
	if service.createErr != nil {
		return nil, service.createErr
	}
	return &kasmv1alpha1.KasmWorkspace{
		ObjectMeta: metav1.ObjectMeta{
			Name:      request.Metadata.Name,
			Namespace: request.Metadata.Namespace,
		},
		Spec: request.Spec,
	}, nil
}

func (service *fakeWorkspaceService) Get(
	_ context.Context,
	namespace string,
	name string,
) (*platform.WorkspaceDetail, error) {
	service.getNamespace = namespace
	service.getName = name
	return &platform.WorkspaceDetail{
		Workspace: &kasmv1alpha1.KasmWorkspace{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		},
	}, nil
}

func (service *fakeWorkspaceService) Update(
	_ context.Context,
	namespace string,
	name string,
	request platform.UpdateWorkspaceRequest,
) (*kasmv1alpha1.KasmWorkspace, error) {
	service.updateNamespace = namespace
	service.updateName = name
	return &kasmv1alpha1.KasmWorkspace{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec:       request.Spec,
	}, nil
}

func (service *fakeWorkspaceService) Delete(
	_ context.Context,
	namespace string,
	name string,
) error {
	service.deleteNamespace = namespace
	service.deleteName = name
	return nil
}

func (service *fakeWorkspaceService) Action(
	_ context.Context,
	namespace string,
	name string,
	request platform.ActionRequest,
) (*platform.ActionResult, error) {
	service.action = request
	service.actionNamespace = namespace
	service.actionName = name
	return &platform.ActionResult{
		Action:    request.Action,
		Namespace: namespace,
		Name:      name,
	}, nil
}

func (service *fakeWorkspaceService) Credentials(
	context.Context,
	string,
	string,
) (platform.WorkspaceCredentials, error) {
	return service.credentials, nil
}

func (service *fakeWorkspaceService) Logs(
	_ context.Context,
	_ string,
	_ string,
	options platform.LogOptions,
) (string, error) {
	service.logOptions = options
	return "logs", nil
}

func testWorkspaceRouter(t *testing.T, service platform.WorkspaceService) http.Handler {
	t.Helper()
	passwordHash, err := security.HashPassword("correct-password")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	router, err := NewRouter(Config{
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
		Workspaces: service,
	})
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}
	return router
}

func authenticatedWorkspaceRequest(
	t *testing.T,
	router http.Handler,
	method string,
	path string,
	body string,
	withCSRF bool,
) *http.Request {
	t.Helper()
	sessionCookie, csrfCookie, csrfToken := loginAndCSRF(t, router)
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	request.AddCookie(sessionCookie)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if withCSRF {
		request.AddCookie(csrfCookie)
		request.Header.Set("X-CSRF-Token", csrfToken)
	}
	return request
}
