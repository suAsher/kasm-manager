package security

import (
	"strings"
	"testing"
	"time"
)

func fixtureGrantManager(now func() time.Time) *GrantManager {
	return NewGrantManager(
		[]byte("0123456789abcdef0123456789abcdef"),
		time.Hour,
		now,
	)
}

func TestGrantManagerIssuesAndVerifiesAWorkspaceGrant(t *testing.T) {
	// Arrange
	clock := time.Date(2026, 8, 13, 10, 0, 0, 0, time.UTC)
	manager := fixtureGrantManager(func() time.Time { return clock })

	// Act
	token, claims, err := manager.New("test", "brower-1", "zhangsan", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	verified, err := manager.Verify(token)

	// Assert
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if verified.Namespace != "test" || verified.Name != "brower-1" {
		t.Fatalf("claims = %+v", verified)
	}
	if verified.Subject != "zhangsan" {
		t.Fatalf("subject = %q", verified.Subject)
	}
	if !verified.ExpiresAt.Equal(claims.ExpiresAt) {
		t.Fatalf("expiry = %v, want %v", verified.ExpiresAt, claims.ExpiresAt)
	}
}

func TestGrantAuthorizesOnlyItsOwnWorkspace(t *testing.T) {
	// Arrange
	clock := time.Date(2026, 8, 13, 10, 0, 0, 0, time.UTC)
	manager := fixtureGrantManager(func() time.Time { return clock })
	token, _, err := manager.New("test", "brower-1", "", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	claims, err := manager.Verify(token)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}

	tests := []struct {
		name      string
		namespace string
		workspace string
		want      bool
	}{
		{name: "same workspace", namespace: "test", workspace: "brower-1", want: true},
		{name: "different workspace", namespace: "test", workspace: "brower-2", want: false},
		{name: "different namespace", namespace: "prod", workspace: "brower-1", want: false},
		{name: "empty target", namespace: "", workspace: "", want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Act
			got := claims.Authorizes(test.namespace, test.workspace)

			// Assert
			if got != test.want {
				t.Fatalf("Authorizes(%q, %q) = %v, want %v",
					test.namespace, test.workspace, got, test.want)
			}
		})
	}
}

func TestGrantManagerRejectsExpiredGrants(t *testing.T) {
	// Arrange
	clock := time.Date(2026, 8, 13, 10, 0, 0, 0, time.UTC)
	manager := fixtureGrantManager(func() time.Time { return clock })
	token, _, err := manager.New("test", "brower-1", "", time.Minute)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	// Act
	clock = clock.Add(2 * time.Minute)
	_, err = manager.Verify(token)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("Verify() error = %v, want an expiry error", err)
	}
}

func TestGrantManagerRejectsTamperedTokens(t *testing.T) {
	// Arrange
	clock := time.Date(2026, 8, 13, 10, 0, 0, 0, time.UTC)
	manager := fixtureGrantManager(func() time.Time { return clock })
	token, _, err := manager.New("test", "brower-1", "", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	payload, signature, _ := strings.Cut(token, ".")

	// A payload rewritten to name another workspace, kept with the original
	// signature, is the exact escalation the signature has to stop.
	forged, _, err := fixtureGrantManager(func() time.Time { return clock }).
		New("test", "brower-2", "", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	forgedPayload, _, _ := strings.Cut(forged, ".")

	tests := []struct {
		name  string
		token string
	}{
		{name: "swapped payload", token: forgedPayload + "." + signature},
		{name: "swapped signature", token: payload + ".AAAA"},
		{name: "missing signature", token: payload},
		{name: "empty token", token: ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Act
			_, err := manager.Verify(test.token)

			// Assert
			if err == nil {
				t.Fatalf("Verify(%q) accepted a tampered token", test.token)
			}
		})
	}
}

func TestGrantManagerRejectsTokensSignedWithAnotherKey(t *testing.T) {
	// Arrange
	clock := time.Date(2026, 8, 13, 10, 0, 0, 0, time.UTC)
	issuer := NewGrantManager(
		[]byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"),
		time.Hour,
		func() time.Time { return clock },
	)
	verifier := NewGrantManager(
		[]byte("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"),
		time.Hour,
		func() time.Time { return clock },
	)
	token, _, err := issuer.New("test", "brower-1", "", 0)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	// Act
	_, err = verifier.Verify(token)

	// Assert
	if err == nil {
		t.Fatal("Verify() accepted a token signed with a different key")
	}
}

func TestGrantManagerRequiresAStrongKeyAndPositiveLifetime(t *testing.T) {
	tests := []struct {
		name    string
		manager *GrantManager
	}{
		{
			name:    "short key",
			manager: NewGrantManager([]byte("too-short"), time.Hour, time.Now),
		},
		{
			name: "non-positive lifetime",
			manager: NewGrantManager(
				[]byte("0123456789abcdef0123456789abcdef"),
				0,
				time.Now,
			),
		},
		{
			name: "missing clock",
			manager: NewGrantManager(
				[]byte("0123456789abcdef0123456789abcdef"),
				time.Hour,
				nil,
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.manager.Validate(); err == nil {
				t.Fatal("Validate() accepted an unsafe configuration")
			}
		})
	}
}
