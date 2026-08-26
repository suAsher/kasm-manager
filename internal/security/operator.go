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

// OperatorClaims authorises somebody to watch and restart the desktops in one
// namespace, and nothing else.
//
// It is deliberately weaker than an administrator session: it cannot create or
// delete workspaces, cannot read credentials, and cannot reach the console at
// all. The person coordinating a room full of annotators needs to see who is
// connected and power-cycle a stuck desktop; handing them the console would
// give them every other capability too.
type OperatorClaims struct {
	Namespace string
	Subject   string
	IssuedAt  time.Time
	ExpiresAt time.Time
}

type operatorPayload struct {
	Namespace string `json:"ns"`
	Subject   string `json:"sub,omitempty"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

type OperatorManager struct {
	signingKey []byte
	ttl        time.Duration
	now        func() time.Time
}

func NewOperatorManager(
	signingKey []byte,
	ttl time.Duration,
	now func() time.Time,
) *OperatorManager {
	return &OperatorManager{
		signingKey: append([]byte(nil), signingKey...),
		ttl:        ttl,
		now:        now,
	}
}

func (manager *OperatorManager) TTL() time.Duration {
	return manager.ttl
}

func (manager *OperatorManager) New(
	namespace string,
	subject string,
	ttl time.Duration,
) (string, OperatorClaims, error) {
	if err := manager.Validate(); err != nil {
		return "", OperatorClaims{}, err
	}
	if namespace == "" {
		return "", OperatorClaims{}, fmt.Errorf("operator namespace is required")
	}
	if ttl <= 0 {
		ttl = manager.ttl
	}
	now := manager.now().UTC()
	claims := OperatorClaims{
		Namespace: namespace,
		Subject:   subject,
		IssuedAt:  now,
		ExpiresAt: now.Add(ttl),
	}
	payload, err := json.Marshal(operatorPayload{
		Namespace: claims.Namespace,
		Subject:   claims.Subject,
		IssuedAt:  claims.IssuedAt.Unix(),
		ExpiresAt: claims.ExpiresAt.Unix(),
	})
	if err != nil {
		return "", OperatorClaims{}, fmt.Errorf("encode operator payload: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(manager.sign(payload))
	return token, claims, nil
}

func (manager *OperatorManager) Verify(token string) (OperatorClaims, error) {
	if err := manager.Validate(); err != nil {
		return OperatorClaims{}, err
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return OperatorClaims{}, fmt.Errorf("invalid operator token")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return OperatorClaims{}, fmt.Errorf("invalid operator payload")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return OperatorClaims{}, fmt.Errorf("invalid operator signature")
	}
	if subtle.ConstantTimeCompare(signature, manager.sign(payloadBytes)) != 1 {
		return OperatorClaims{}, fmt.Errorf("invalid operator signature")
	}

	var payload operatorPayload
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return OperatorClaims{}, fmt.Errorf("invalid operator payload")
	}
	claims := OperatorClaims{
		Namespace: payload.Namespace,
		Subject:   payload.Subject,
		IssuedAt:  time.Unix(payload.IssuedAt, 0).UTC(),
		ExpiresAt: time.Unix(payload.ExpiresAt, 0).UTC(),
	}
	if claims.Namespace == "" {
		return OperatorClaims{}, fmt.Errorf("invalid operator claims")
	}
	now := manager.now().UTC()
	if !now.Before(claims.ExpiresAt) {
		return OperatorClaims{}, fmt.Errorf("operator token expired")
	}
	if claims.IssuedAt.After(now.Add(time.Minute)) ||
		claims.ExpiresAt.Before(claims.IssuedAt) {
		return OperatorClaims{}, fmt.Errorf("invalid operator timestamps")
	}
	return claims, nil
}

// Authorizes reports whether the token covers the requested namespace. Callers
// must use this rather than comparing fields themselves, so a token for one
// namespace can never be replayed against another.
func (claims OperatorClaims) Authorizes(namespace string) bool {
	return claims.Namespace != "" && claims.Namespace == namespace
}

func (manager *OperatorManager) Validate() error {
	if len(manager.signingKey) < 32 {
		return fmt.Errorf("operator signing key must contain at least 32 bytes")
	}
	if manager.ttl <= 0 {
		return fmt.Errorf("operator token lifetime must be greater than zero")
	}
	if manager.now == nil {
		return fmt.Errorf("operator clock is required")
	}
	return nil
}

func (manager *OperatorManager) sign(payload []byte) []byte {
	mac := hmac.New(sha256.New, manager.signingKey)
	_, _ = mac.Write(payload)
	return mac.Sum(nil)
}
