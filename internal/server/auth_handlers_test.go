package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"wellspiking.ai/platform/kasm-manager/internal/security"
)

func TestLoginCookieIsHardened(t *testing.T) {
	router := testAuthRouter(t)
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/auth/login",
		bytes.NewBufferString(`{"username":"admin","password":"correct-password"}`),
	)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Cache-Control") != "no-store, private" {
		t.Fatalf("Cache-Control = %q", recorder.Header().Get("Cache-Control"))
	}
	cookie := findCookie(t, recorder.Result(), SessionCookieName)
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("unsafe cookie: %#v", cookie)
	}
	if cookie.Path != "/" {
		t.Fatalf("cookie path = %q", cookie.Path)
	}
}

func TestLoginRejectsTrailingJSON(t *testing.T) {
	router := testAuthRouter(t)
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/auth/login",
		bytes.NewBufferString(
			`{"username":"admin","password":"correct-password"}{"password":"second"}`,
		),
	)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}
}

func TestLoginRejectsWrongCredentialsWithoutLeakingDetails(t *testing.T) {
	router := testAuthRouter(t)
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/auth/login",
		bytes.NewBufferString(`{"username":"admin","password":"wrong-password"}`),
	)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", recorder.Code)
	}
	if bytes.Contains(recorder.Body.Bytes(), []byte("wrong-password")) ||
		bytes.Contains(recorder.Body.Bytes(), []byte("argon2")) {
		t.Fatalf("sensitive details leaked: %s", recorder.Body.String())
	}
}

func TestProtectedSessionAndCSRFEndpoints(t *testing.T) {
	router := testAuthRouter(t)
	login := httptest.NewRequest(
		http.MethodPost,
		"/api/auth/login",
		bytes.NewBufferString(`{"username":"admin","password":"correct-password"}`),
	)
	login.Header.Set("Content-Type", "application/json")
	loginRecorder := httptest.NewRecorder()
	router.ServeHTTP(loginRecorder, login)
	sessionCookie := findCookie(t, loginRecorder.Result(), SessionCookieName)

	sessionRequest := httptest.NewRequest(http.MethodGet, "/api/auth/session", nil)
	sessionRequest.AddCookie(sessionCookie)
	sessionRecorder := httptest.NewRecorder()
	router.ServeHTTP(sessionRecorder, sessionRequest)
	if sessionRecorder.Code != http.StatusOK {
		t.Fatalf("session status = %d body=%s", sessionRecorder.Code, sessionRecorder.Body.String())
	}

	csrfRequest := httptest.NewRequest(http.MethodGet, "/api/auth/csrf", nil)
	csrfRequest.AddCookie(sessionCookie)
	csrfRecorder := httptest.NewRecorder()
	router.ServeHTTP(csrfRecorder, csrfRequest)
	if csrfRecorder.Code != http.StatusOK {
		t.Fatalf("CSRF status = %d body=%s", csrfRecorder.Code, csrfRecorder.Body.String())
	}
	csrfCookie := findCookie(t, csrfRecorder.Result(), CSRFCookieName)
	if csrfCookie.HttpOnly {
		t.Fatal("CSRF cookie must be readable for double-submit")
	}

	var payload struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(csrfRecorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode CSRF response: %v", err)
	}
	if payload.Data.Token == "" || payload.Data.Token != csrfCookie.Value {
		t.Fatalf("CSRF response/cookie mismatch: %#v %#v", payload, csrfCookie)
	}
}

func TestLoginRateLimitReturnsTooManyRequests(t *testing.T) {
	router := testAuthRouter(t)
	for range 5 {
		request := httptest.NewRequest(
			http.MethodPost,
			"/api/auth/login",
			bytes.NewBufferString(`{"username":"admin","password":"wrong-password"}`),
		)
		request.RemoteAddr = "192.0.2.1:1234"
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
	}

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/auth/login",
		bytes.NewBufferString(`{"username":"admin","password":"wrong-password"}`),
	)
	request.RemoteAddr = "192.0.2.1:1234"
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Retry-After") == "" {
		t.Fatal("Retry-After header is missing")
	}
}

func TestLoginValidatesContentTypeAndPayload(t *testing.T) {
	router := testAuthRouter(t)
	tests := []struct {
		name        string
		contentType string
		body        string
		wantStatus  int
	}{
		{
			name:        "unsupported content type",
			contentType: "text/plain",
			body:        `{"username":"admin","password":"correct-password"}`,
			wantStatus:  http.StatusUnsupportedMediaType,
		},
		{
			name:        "malformed JSON",
			contentType: "application/json",
			body:        `{"username":`,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "unknown field",
			contentType: "application/json",
			body:        `{"username":"admin","password":"correct-password","role":"admin"}`,
			wantStatus:  http.StatusBadRequest,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(
				http.MethodPost,
				"/api/auth/login",
				bytes.NewBufferString(test.body),
			)
			request.Header.Set("Content-Type", test.contentType)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			if recorder.Code != test.wantStatus {
				t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestAuthEndpointsRequireSession(t *testing.T) {
	router := testAuthRouter(t)
	for _, path := range []string{"/api/auth/session", "/api/auth/csrf"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("%s status = %d", path, recorder.Code)
		}
	}
}

func TestLogoutRequiresCSRFAndClearsCookies(t *testing.T) {
	router := testAuthRouter(t)
	sessionCookie, csrfCookie, csrfToken := loginAndCSRF(t, router)

	invalidRequest := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	invalidRequest.AddCookie(sessionCookie)
	invalidRequest.AddCookie(csrfCookie)
	invalidRequest.Header.Set("X-CSRF-Token", "wrong")
	invalidRecorder := httptest.NewRecorder()
	router.ServeHTTP(invalidRecorder, invalidRequest)
	if invalidRecorder.Code != http.StatusForbidden {
		t.Fatalf("invalid CSRF status = %d", invalidRecorder.Code)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	request.AddCookie(sessionCookie)
	request.AddCookie(csrfCookie)
	request.Header.Set("X-CSRF-Token", csrfToken)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("logout status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	for _, name := range []string{SessionCookieName, CSRFCookieName} {
		cookie := findCookie(t, recorder.Result(), name)
		if cookie.MaxAge != -1 {
			t.Fatalf("cookie %s MaxAge = %d", name, cookie.MaxAge)
		}
	}
}

func TestNewRouterRejectsIncompleteConfiguration(t *testing.T) {
	if _, err := NewRouter(Config{}); err == nil {
		t.Fatal("incomplete configuration was accepted")
	}
}

func TestNewRouterRejectsWeakSigningKeys(t *testing.T) {
	passwordHash, err := security.HashPassword("correct-password")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	_, err = NewRouter(Config{
		AdminUsername: "admin",
		PasswordHash:  passwordHash,
		Sessions: security.NewSessionManager(
			[]byte("short"),
			15*time.Minute,
			8*time.Hour,
			time.Now,
		),
		CSRF: security.NewCSRFManager([]byte("short")),
		LoginLimiter: security.NewLoginLimiter(
			5,
			15*time.Minute,
			15*time.Minute,
			time.Now,
		),
	})
	if err == nil {
		t.Fatal("weak signing keys were accepted")
	}
}

func TestClientIPHandlesAddressesWithoutPorts(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "192.0.2.10"
	if got := clientIP(request); got != "192.0.2.10" {
		t.Fatalf("clientIP() = %q", got)
	}
}

func testAuthRouter(t *testing.T) http.Handler {
	t.Helper()
	passwordHash, err := security.HashPassword("correct-password")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	sessionManager := security.NewSessionManager(
		[]byte("01234567890123456789012345678901"),
		15*time.Minute,
		8*time.Hour,
		time.Now,
	)
	csrfManager := security.NewCSRFManager([]byte("abcdefghijklmnopqrstuvwxyz123456"))
	limiter := security.NewLoginLimiter(5, 15*time.Minute, 15*time.Minute, time.Now)

	router, err := NewRouter(Config{
		AdminUsername: "admin",
		PasswordHash:  passwordHash,
		Sessions:      sessionManager,
		CSRF:          csrfManager,
		LoginLimiter:  limiter,
	})
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}
	return router
}

func loginAndCSRF(t *testing.T, router http.Handler) (*http.Cookie, *http.Cookie, string) {
	t.Helper()
	login := httptest.NewRequest(
		http.MethodPost,
		"/api/auth/login",
		bytes.NewBufferString(`{"username":"admin","password":"correct-password"}`),
	)
	login.Header.Set("Content-Type", "application/json")
	loginRecorder := httptest.NewRecorder()
	router.ServeHTTP(loginRecorder, login)
	sessionCookie := findCookie(t, loginRecorder.Result(), SessionCookieName)

	csrfRequest := httptest.NewRequest(http.MethodGet, "/api/auth/csrf", nil)
	csrfRequest.AddCookie(sessionCookie)
	csrfRecorder := httptest.NewRecorder()
	router.ServeHTTP(csrfRecorder, csrfRequest)
	csrfCookie := findCookie(t, csrfRecorder.Result(), CSRFCookieName)

	var payload struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(csrfRecorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode CSRF response: %v", err)
	}
	return sessionCookie, csrfCookie, payload.Data.Token
}

func findCookie(t *testing.T, response *http.Response, name string) *http.Cookie {
	t.Helper()
	for _, cookie := range response.Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	t.Fatalf("cookie %q not found", name)
	return nil
}
