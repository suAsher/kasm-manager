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

func TestLoginCookieCanBeConfiguredForPlainHTTP(t *testing.T) {
	router := testAuthRouter(t, func(config *Config) {
		config.InsecureCookies = true
	})
	login := httptest.NewRequest(
		http.MethodPost,
		"/api/auth/login",
		bytes.NewBufferString(`{"username":"admin","password":"correct-password"}`),
	)
	login.Header.Set("Content-Type", "application/json")
	loginRecorder := httptest.NewRecorder()

	router.ServeHTTP(loginRecorder, login)

	if loginRecorder.Code != http.StatusOK {
		t.Fatalf("login status = %d body = %s", loginRecorder.Code, loginRecorder.Body.String())
	}
	if hasCookie(loginRecorder.Result(), SessionCookieName) {
		t.Fatal("secure __Host session cookie was set in plain HTTP mode")
	}
	sessionCookie := findCookie(t, loginRecorder.Result(), "kasm_session")
	if sessionCookie.Secure || !sessionCookie.HttpOnly ||
		sessionCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("plain HTTP session cookie flags = %#v", sessionCookie)
	}

	sessionRequest := httptest.NewRequest(http.MethodGet, "/api/auth/session", nil)
	sessionRequest.AddCookie(sessionCookie)
	sessionRecorder := httptest.NewRecorder()
	router.ServeHTTP(sessionRecorder, sessionRequest)
	if sessionRecorder.Code != http.StatusOK {
		t.Fatalf("session status = %d body=%s", sessionRecorder.Code, sessionRecorder.Body.String())
	}
	refreshedSessionCookie := findCookie(t, sessionRecorder.Result(), "kasm_session")
	if refreshedSessionCookie.Secure {
		t.Fatalf("refreshed session cookie should be usable over HTTP: %#v", refreshedSessionCookie)
	}

	csrfRequest := httptest.NewRequest(http.MethodGet, "/api/auth/csrf", nil)
	csrfRequest.AddCookie(refreshedSessionCookie)
	csrfRecorder := httptest.NewRecorder()
	router.ServeHTTP(csrfRecorder, csrfRequest)
	if csrfRecorder.Code != http.StatusOK {
		t.Fatalf("CSRF status = %d body=%s", csrfRecorder.Code, csrfRecorder.Body.String())
	}
	if hasCookie(csrfRecorder.Result(), CSRFCookieName) {
		t.Fatal("secure __Host CSRF cookie was set in plain HTTP mode")
	}
	csrfCookie := findCookie(t, csrfRecorder.Result(), "kasm_csrf")
	if csrfCookie.Secure || csrfCookie.HttpOnly {
		t.Fatalf("plain HTTP CSRF cookie flags = %#v", csrfCookie)
	}

	var payload struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(csrfRecorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode CSRF response: %v", err)
	}
	logout := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	logout.AddCookie(refreshedSessionCookie)
	logout.AddCookie(csrfCookie)
	logout.Header.Set("X-CSRF-Token", payload.Data.Token)
	logoutRecorder := httptest.NewRecorder()
	router.ServeHTTP(logoutRecorder, logout)
	if logoutRecorder.Code != http.StatusOK {
		t.Fatalf("logout status = %d body=%s", logoutRecorder.Code, logoutRecorder.Body.String())
	}
	for _, name := range []string{"kasm_session", "kasm_csrf"} {
		cookie := findCookie(t, logoutRecorder.Result(), name)
		if cookie.Secure || cookie.MaxAge != -1 {
			t.Fatalf("clear cookie %s flags = %#v", name, cookie)
		}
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

func testAuthRouter(t *testing.T, options ...func(*Config)) http.Handler {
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

	config := Config{
		AdminUsername: "admin",
		PasswordHash:  passwordHash,
		Sessions:      sessionManager,
		CSRF:          csrfManager,
		LoginLimiter:  limiter,
	}
	for _, option := range options {
		option(&config)
	}

	router, err := NewRouter(config)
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

func hasCookie(response *http.Response, name string) bool {
	for _, cookie := range response.Cookies() {
		if cookie.Name == name {
			return true
		}
	}
	return false
}
