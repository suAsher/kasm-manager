package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
)

type CSRFManager struct {
	signingKey []byte
}

func NewCSRFManager(signingKey []byte) *CSRFManager {
	return &CSRFManager{signingKey: append([]byte(nil), signingKey...)}
}

func (manager *CSRFManager) Validate() error {
	if len(manager.signingKey) < 32 {
		return fmt.Errorf("CSRF signing key must contain at least 32 bytes")
	}
	return nil
}

func (manager *CSRFManager) Issue(sessionID string) (string, error) {
	if err := manager.Validate(); err != nil {
		return "", err
	}
	if sessionID == "" {
		return "", fmt.Errorf("session ID is required")
	}
	nonce, err := generateRandomString(
		32,
		"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_",
	)
	if err != nil {
		return "", err
	}
	signature := manager.sign(sessionID, nonce)
	return nonce + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

func (manager *CSRFManager) Verify(
	sessionID string,
	headerToken string,
	cookieToken string,
) error {
	if subtle.ConstantTimeCompare([]byte(headerToken), []byte(cookieToken)) != 1 {
		return fmt.Errorf("CSRF header and cookie do not match")
	}
	parts := strings.Split(headerToken, ".")
	if len(parts) != 2 || parts[0] == "" {
		return fmt.Errorf("invalid CSRF token")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return fmt.Errorf("invalid CSRF signature")
	}
	expected := manager.sign(sessionID, parts[0])
	if subtle.ConstantTimeCompare(signature, expected) != 1 {
		return fmt.Errorf("invalid CSRF signature")
	}
	return nil
}

func (manager *CSRFManager) sign(sessionID, nonce string) []byte {
	mac := hmac.New(sha256.New, manager.signingKey)
	_, _ = mac.Write([]byte(sessionID))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(nonce))
	return mac.Sum(nil)
}
