package security

import (
	"strings"
	"testing"
	"time"
)

func TestGeneratedVNCPassphraseHasRequiredEntropy(t *testing.T) {
	first, err := GenerateVNCPassphrase()
	if err != nil {
		t.Fatalf("GenerateVNCPassphrase() error = %v", err)
	}
	second, err := GenerateVNCPassphrase()
	if err != nil {
		t.Fatalf("GenerateVNCPassphrase() second error = %v", err)
	}
	if len(first) != 24 {
		t.Fatalf("password length = %d", len(first))
	}
	if strings.ContainsAny(first, " \t\n") {
		t.Fatalf("password contains whitespace: %q", first)
	}
	if first == second {
		t.Fatal("two generated passwords unexpectedly match")
	}
}

func TestArgon2IDPasswordRoundTrip(t *testing.T) {
	encoded, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$") {
		t.Fatalf("hash = %q", encoded)
	}
	if !VerifyPassword(encoded, "correct horse battery staple") {
		t.Fatal("correct password was rejected")
	}
	if VerifyPassword(encoded, "wrong password") {
		t.Fatal("wrong password was accepted")
	}
}

func TestPasswordHashRejectsEmptyAndMalformedValues(t *testing.T) {
	if _, err := HashPassword(""); err == nil {
		t.Fatal("empty password was accepted")
	}
	malformed := []string{
		"",
		"$scrypt$v=1$m=1$bad$bad",
		"$argon2id$v=18$m=65536,t=1,p=4$bad$bad",
		"$argon2id$v=19$m=1,t=1,p=1$YWJjZGVmZ2hpamtsbW5vcA$YWJjZGVmZ2hpamtsbW5vcA",
		"$argon2id$v=19$m=65536,t=1,p=4$bad-base64$bad-base64",
	}
	for _, encoded := range malformed {
		if VerifyPassword(encoded, "password") {
			t.Fatalf("malformed hash was accepted: %q", encoded)
		}
	}
}

func TestSessionManagerRejectsExpiredTamperedAndIdleSessions(t *testing.T) {
	now := time.Date(2026, time.June, 25, 12, 0, 0, 0, time.UTC)
	manager := NewSessionManager(
		[]byte("01234567890123456789012345678901"),
		15*time.Minute,
		8*time.Hour,
		func() time.Time { return now },
	)

	token, claims, err := manager.New("admin")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if claims.Subject != "admin" {
		t.Fatalf("subject = %q", claims.Subject)
	}
	if _, err := manager.Verify(token + "tampered"); err == nil {
		t.Fatal("tampered token was accepted")
	}
	if _, err := manager.Verify("not-a-token"); err == nil {
		t.Fatal("malformed token was accepted")
	}

	now = now.Add(16 * time.Minute)
	if _, err := manager.Verify(token); err == nil || !strings.Contains(err.Error(), "idle") {
		t.Fatalf("idle verification error = %v", err)
	}

	now = claims.AbsoluteExpiresAt.Add(time.Second)
	if _, err := manager.Verify(token); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expiry verification error = %v", err)
	}
}

func TestSessionManagerRefreshesValidSession(t *testing.T) {
	now := time.Date(2026, time.June, 25, 12, 0, 0, 0, time.UTC)
	manager := NewSessionManager(
		[]byte("01234567890123456789012345678901"),
		15*time.Minute,
		8*time.Hour,
		func() time.Time { return now },
	)
	token, claims, err := manager.New("admin")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if manager.AbsoluteTimeout() != 8*time.Hour {
		t.Fatalf("absolute timeout = %s", manager.AbsoluteTimeout())
	}
	if _, err := manager.Verify(token); err != nil {
		t.Fatalf("Verify() error = %v", err)
	}

	now = now.Add(5 * time.Minute)
	refreshedToken, refreshedClaims, err := manager.Refresh(claims)
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if refreshedToken == token {
		t.Fatal("refresh did not update the token")
	}
	if !refreshedClaims.LastActivityAt.Equal(now) {
		t.Fatalf("last activity = %s", refreshedClaims.LastActivityAt)
	}
}

func TestSessionManagerRejectsInvalidConfiguration(t *testing.T) {
	invalidManagers := []*SessionManager{
		NewSessionManager([]byte("short"), time.Minute, time.Hour, time.Now),
		NewSessionManager(
			[]byte("01234567890123456789012345678901"),
			time.Hour,
			time.Minute,
			time.Now,
		),
		NewSessionManager(
			[]byte("01234567890123456789012345678901"),
			time.Minute,
			time.Hour,
			nil,
		),
	}
	for _, manager := range invalidManagers {
		if _, _, err := manager.New("admin"); err == nil {
			t.Fatal("invalid session manager configuration was accepted")
		}
	}

	manager := NewSessionManager(
		[]byte("01234567890123456789012345678901"),
		time.Minute,
		time.Hour,
		time.Now,
	)
	if _, _, err := manager.New(""); err == nil {
		t.Fatal("empty session subject was accepted")
	}
}

func TestCSRFTokenIsBoundToSessionAndCookie(t *testing.T) {
	manager := NewCSRFManager([]byte("abcdefghijklmnopqrstuvwxyz123456"))
	token, err := manager.Issue("session-a")
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	if err := manager.Verify("session-a", token, token); err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if err := manager.Verify("session-b", token, token); err == nil {
		t.Fatal("token was accepted for another session")
	}
	if err := manager.Verify("session-a", token, "different-cookie"); err == nil {
		t.Fatal("header/cookie mismatch was accepted")
	}
	if err := manager.Verify("session-a", "malformed", "malformed"); err == nil {
		t.Fatal("malformed CSRF token was accepted")
	}
}

func TestCSRFManagerRejectsInvalidConfiguration(t *testing.T) {
	manager := NewCSRFManager([]byte("short"))
	if _, err := manager.Issue("session"); err == nil {
		t.Fatal("short CSRF signing key was accepted")
	}
	manager = NewCSRFManager([]byte("abcdefghijklmnopqrstuvwxyz123456"))
	if _, err := manager.Issue(""); err == nil {
		t.Fatal("empty session ID was accepted")
	}
}

func TestLoginLimiterLocksAfterFiveFailures(t *testing.T) {
	now := time.Date(2026, time.June, 25, 12, 0, 0, 0, time.UTC)
	limiter := NewLoginLimiter(5, 15*time.Minute, 15*time.Minute, func() time.Time { return now })

	for range 5 {
		if allowed, _ := limiter.Allow("192.0.2.1"); !allowed {
			t.Fatal("request blocked before failure threshold")
		}
		limiter.RecordFailure("192.0.2.1")
	}
	if allowed, retryAfter := limiter.Allow("192.0.2.1"); allowed || retryAfter <= 0 {
		t.Fatalf("allowed = %v retryAfter = %s", allowed, retryAfter)
	}

	now = now.Add(16 * time.Minute)
	if allowed, _ := limiter.Allow("192.0.2.1"); !allowed {
		t.Fatal("request remained blocked after lockout")
	}
	limiter.RecordFailure("192.0.2.1")
	limiter.Reset("192.0.2.1")
	if allowed, _ := limiter.Allow("192.0.2.1"); !allowed {
		t.Fatal("reset key remained blocked")
	}
}
