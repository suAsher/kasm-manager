package security

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
)

// tokenBytes is the entropy behind an opaque identifier. 128 bits makes a
// collision between two independently generated identifiers not worth
// reasoning about.
const tokenBytes = 16

// GenerateToken returns a URL-safe random identifier.
//
// It carries no claims and is never verified: it exists only so that two values
// can be compared for equality, as with the per-browser holder used to arbitrate
// desktop occupancy. Anything that needs to be trusted must be signed instead.
func GenerateToken() (string, error) {
	buffer := make([]byte, tokenBytes)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buffer), nil
}
