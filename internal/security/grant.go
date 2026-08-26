package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// GrantClaims authorises a single end user to reach exactly one workspace
// through the portal proxy. Grants are deliberately narrower than an
// administrator session: they never confer access to the management API and
// they cannot be widened to a second workspace.
type GrantClaims struct {
	Namespace string
	Name      string
	Subject   string
	IssuedAt  time.Time
	ExpiresAt time.Time
}

type grantPayload struct {
	Namespace string `json:"ns"`
	Name      string `json:"n"`
	Subject   string `json:"sub,omitempty"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

type GrantManager struct {
	signingKey []byte
	ttl        time.Duration
	now        func() time.Time
}

func NewGrantManager(
	signingKey []byte,
	ttl time.Duration,
	now func() time.Time,
) *GrantManager {
	return &GrantManager{
		signingKey: append([]byte(nil), signingKey...),
		ttl:        ttl,
		now:        now,
	}
}

func (manager *GrantManager) TTL() time.Duration {
	return manager.ttl
}

// NeedsRenewal reports whether a grant in active use is past its half-life and
// should be re-issued.
//
// The check lives here so it reads the same clock the manager signs with;
// deciding it against the wall clock elsewhere would silently disagree with
// issuing and expiry. Waiting for the half-life keeps a page full of assets
// from re-signing a cookie on every request.
func (manager *GrantManager) NeedsRenewal(claims GrantClaims, ttl time.Duration) bool {
	if ttl <= 0 {
		ttl = manager.ttl
	}
	if ttl <= 0 || manager.now == nil {
		return false
	}
	return manager.now().UTC().Add(ttl / 2).After(claims.ExpiresAt)
}

// New issues a grant for one workspace. The subject is free-form and only
// carried for auditing; it is not used for authorisation. A ttl of zero or less
// falls back to the manager's default lifetime.
func (manager *GrantManager) New(
	namespace string,
	name string,
	subject string,
	ttl time.Duration,
) (string, GrantClaims, error) {
	if err := manager.Validate(); err != nil {
		return "", GrantClaims{}, err
	}
	if namespace == "" || name == "" {
		return "", GrantClaims{}, fmt.Errorf("grant namespace and name are required")
	}
	if ttl <= 0 {
		ttl = manager.ttl
	}
	now := manager.now().UTC()
	claims := GrantClaims{
		Namespace: namespace,
		Name:      name,
		Subject:   subject,
		IssuedAt:  now,
		ExpiresAt: now.Add(ttl),
	}
	token, err := manager.encode(claims)
	return token, claims, err
}

func (manager *GrantManager) Verify(token string) (GrantClaims, error) {
	if err := manager.Validate(); err != nil {
		return GrantClaims{}, err
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return GrantClaims{}, fmt.Errorf("invalid grant token")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return GrantClaims{}, fmt.Errorf("invalid grant payload")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return GrantClaims{}, fmt.Errorf("invalid grant signature")
	}
	if subtle.ConstantTimeCompare(signature, manager.sign(payloadBytes)) != 1 {
		return GrantClaims{}, fmt.Errorf("invalid grant signature")
	}

	var payload grantPayload
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return GrantClaims{}, fmt.Errorf("invalid grant payload")
	}
	claims := GrantClaims{
		Namespace: payload.Namespace,
		Name:      payload.Name,
		Subject:   payload.Subject,
		IssuedAt:  time.Unix(payload.IssuedAt, 0).UTC(),
		ExpiresAt: time.Unix(payload.ExpiresAt, 0).UTC(),
	}
	if claims.Namespace == "" || claims.Name == "" {
		return GrantClaims{}, fmt.Errorf("invalid grant claims")
	}
	now := manager.now().UTC()
	if !now.Before(claims.ExpiresAt) {
		return GrantClaims{}, fmt.Errorf("grant expired")
	}
	if claims.IssuedAt.After(now.Add(time.Minute)) ||
		claims.ExpiresAt.Before(claims.IssuedAt) {
		return GrantClaims{}, fmt.Errorf("invalid grant timestamps")
	}
	return claims, nil
}

// Authorizes reports whether the grant covers the requested workspace. Callers
// must use this rather than comparing fields themselves so that a grant for one
// workspace can never be replayed against another.
func (claims GrantClaims) Authorizes(namespace string, name string) bool {
	return claims.Namespace != "" &&
		claims.Name != "" &&
		claims.Namespace == namespace &&
		claims.Name == name
}

func (manager *GrantManager) Validate() error {
	if len(manager.signingKey) < 32 {
		return fmt.Errorf("grant signing key must contain at least 32 bytes")
	}
	if manager.ttl <= 0 {
		return fmt.Errorf("grant lifetime must be greater than zero")
	}
	if manager.now == nil {
		return fmt.Errorf("grant clock is required")
	}
	return nil
}

func (manager *GrantManager) encode(claims GrantClaims) (string, error) {
	payloadBytes, err := json.Marshal(grantPayload{
		Namespace: claims.Namespace,
		Name:      claims.Name,
		Subject:   claims.Subject,
		IssuedAt:  claims.IssuedAt.Unix(),
		ExpiresAt: claims.ExpiresAt.Unix(),
	})
	if err != nil {
		return "", fmt.Errorf("encode grant payload: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(payloadBytes) + "." +
		base64.RawURLEncoding.EncodeToString(manager.sign(payloadBytes)), nil
}

func (manager *GrantManager) sign(payload []byte) []byte {
	mac := hmac.New(sha256.New, manager.signingKey)
	_, _ = mac.Write(payload)
	return mac.Sum(nil)
}
