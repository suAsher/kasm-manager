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

type SessionClaims struct {
	ID                string
	Subject           string
	IssuedAt          time.Time
	LastActivityAt    time.Time
	AbsoluteExpiresAt time.Time
}

type sessionPayload struct {
	ID             string `json:"id"`
	Subject        string `json:"sub"`
	IssuedAt       int64  `json:"iat"`
	LastActivity   int64  `json:"last"`
	AbsoluteExpiry int64  `json:"exp"`
}

type SessionManager struct {
	signingKey      []byte
	idleTimeout     time.Duration
	absoluteTimeout time.Duration
	now             func() time.Time
}

func NewSessionManager(
	signingKey []byte,
	idleTimeout time.Duration,
	absoluteTimeout time.Duration,
	now func() time.Time,
) *SessionManager {
	return &SessionManager{
		signingKey:      append([]byte(nil), signingKey...),
		idleTimeout:     idleTimeout,
		absoluteTimeout: absoluteTimeout,
		now:             now,
	}
}

func (manager *SessionManager) New(subject string) (string, SessionClaims, error) {
	if err := manager.validate(); err != nil {
		return "", SessionClaims{}, err
	}
	if subject == "" {
		return "", SessionClaims{}, fmt.Errorf("session subject is required")
	}
	sessionID, err := generateRandomString(
		32,
		"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_",
	)
	if err != nil {
		return "", SessionClaims{}, err
	}
	now := manager.now().UTC()
	claims := SessionClaims{
		ID:                sessionID,
		Subject:           subject,
		IssuedAt:          now,
		LastActivityAt:    now,
		AbsoluteExpiresAt: now.Add(manager.absoluteTimeout),
	}
	token, err := manager.encode(claims)
	return token, claims, err
}

func (manager *SessionManager) Verify(token string) (SessionClaims, error) {
	if err := manager.validate(); err != nil {
		return SessionClaims{}, err
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return SessionClaims{}, fmt.Errorf("invalid session token")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return SessionClaims{}, fmt.Errorf("invalid session payload")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return SessionClaims{}, fmt.Errorf("invalid session signature")
	}
	expected := manager.sign(payloadBytes)
	if subtle.ConstantTimeCompare(signature, expected) != 1 {
		return SessionClaims{}, fmt.Errorf("invalid session signature")
	}

	var payload sessionPayload
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return SessionClaims{}, fmt.Errorf("invalid session payload")
	}
	claims := claimsFromPayload(payload)
	if claims.ID == "" || claims.Subject == "" {
		return SessionClaims{}, fmt.Errorf("invalid session claims")
	}
	now := manager.now().UTC()
	if !now.Before(claims.AbsoluteExpiresAt) {
		return SessionClaims{}, fmt.Errorf("session expired")
	}
	if now.Sub(claims.LastActivityAt) > manager.idleTimeout {
		return SessionClaims{}, fmt.Errorf("session idle timeout exceeded")
	}
	if claims.IssuedAt.After(now.Add(time.Minute)) ||
		claims.LastActivityAt.Before(claims.IssuedAt) ||
		claims.AbsoluteExpiresAt.Before(claims.IssuedAt) {
		return SessionClaims{}, fmt.Errorf("invalid session timestamps")
	}
	return claims, nil
}

func (manager *SessionManager) Refresh(claims SessionClaims) (string, SessionClaims, error) {
	now := manager.now().UTC()
	if !now.Before(claims.AbsoluteExpiresAt) {
		return "", SessionClaims{}, fmt.Errorf("session expired")
	}
	claims.LastActivityAt = now
	token, err := manager.encode(claims)
	return token, claims, err
}

func (manager *SessionManager) AbsoluteTimeout() time.Duration {
	return manager.absoluteTimeout
}

func (manager *SessionManager) Validate() error {
	return manager.validate()
}

func (manager *SessionManager) encode(claims SessionClaims) (string, error) {
	payloadBytes, err := json.Marshal(payloadFromClaims(claims))
	if err != nil {
		return "", fmt.Errorf("encode session payload: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(payloadBytes) + "." +
		base64.RawURLEncoding.EncodeToString(manager.sign(payloadBytes)), nil
}

func (manager *SessionManager) sign(payload []byte) []byte {
	mac := hmac.New(sha256.New, manager.signingKey)
	_, _ = mac.Write(payload)
	return mac.Sum(nil)
}

func (manager *SessionManager) validate() error {
	if len(manager.signingKey) < 32 {
		return fmt.Errorf("session signing key must contain at least 32 bytes")
	}
	if manager.idleTimeout <= 0 || manager.absoluteTimeout <= manager.idleTimeout {
		return fmt.Errorf("invalid session timeouts")
	}
	if manager.now == nil {
		return fmt.Errorf("session clock is required")
	}
	return nil
}

func payloadFromClaims(claims SessionClaims) sessionPayload {
	return sessionPayload{
		ID:             claims.ID,
		Subject:        claims.Subject,
		IssuedAt:       claims.IssuedAt.Unix(),
		LastActivity:   claims.LastActivityAt.Unix(),
		AbsoluteExpiry: claims.AbsoluteExpiresAt.Unix(),
	}
}

func claimsFromPayload(payload sessionPayload) SessionClaims {
	return SessionClaims{
		ID:                payload.ID,
		Subject:           payload.Subject,
		IssuedAt:          time.Unix(payload.IssuedAt, 0).UTC(),
		LastActivityAt:    time.Unix(payload.LastActivity, 0).UTC(),
		AbsoluteExpiresAt: time.Unix(payload.AbsoluteExpiry, 0).UTC(),
	}
}
