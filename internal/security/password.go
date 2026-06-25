package security

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"math/big"
	"strings"

	"golang.org/x/crypto/argon2"
)

const vncPasswordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

type argon2Parameters struct {
	memory      uint32
	iterations  uint32
	parallelism uint8
	saltLength  uint32
	keyLength   uint32
}

var defaultArgon2Parameters = argon2Parameters{
	memory:      64 * 1024,
	iterations:  1,
	parallelism: 4,
	saltLength:  16,
	keyLength:   32,
}

func GenerateVNCPassphrase() (string, error) {
	return generateRandomString(24, vncPasswordAlphabet)
}

func HashPassword(password string) (string, error) {
	if password == "" {
		return "", fmt.Errorf("password must not be empty")
	}
	parameters := defaultArgon2Parameters
	salt := make([]byte, parameters.saltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	hash := argon2.IDKey(
		[]byte(password),
		salt,
		parameters.iterations,
		parameters.memory,
		parameters.parallelism,
		parameters.keyLength,
	)
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		parameters.memory,
		parameters.iterations,
		parameters.parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

func VerifyPassword(encoded, password string) bool {
	parameters, salt, expected, err := decodeArgon2Hash(encoded)
	if err != nil {
		return false
	}
	actual := argon2.IDKey(
		[]byte(password),
		salt,
		parameters.iterations,
		parameters.memory,
		parameters.parallelism,
		uint32(len(expected)),
	)
	return subtle.ConstantTimeCompare(expected, actual) == 1
}

func decodeArgon2Hash(encoded string) (argon2Parameters, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return argon2Parameters{}, nil, nil, fmt.Errorf("invalid Argon2id encoding")
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return argon2Parameters{}, nil, nil, fmt.Errorf("unsupported Argon2id version")
	}

	var parameters argon2Parameters
	if _, err := fmt.Sscanf(
		parts[3],
		"m=%d,t=%d,p=%d",
		&parameters.memory,
		&parameters.iterations,
		&parameters.parallelism,
	); err != nil {
		return argon2Parameters{}, nil, nil, fmt.Errorf("invalid Argon2id parameters")
	}
	if parameters.memory < 8*1024 ||
		parameters.memory > 256*1024 ||
		parameters.iterations < 1 ||
		parameters.iterations > 10 ||
		parameters.parallelism < 1 ||
		parameters.parallelism > 16 {
		return argon2Parameters{}, nil, nil, fmt.Errorf("unsafe Argon2id parameters")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 16 {
		return argon2Parameters{}, nil, nil, fmt.Errorf("invalid Argon2id salt")
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) < 16 {
		return argon2Parameters{}, nil, nil, fmt.Errorf("invalid Argon2id hash")
	}
	return parameters, salt, expected, nil
}

func generateRandomString(length int, alphabet string) (string, error) {
	if length < 1 || alphabet == "" {
		return "", fmt.Errorf("length and alphabet must be non-empty")
	}
	value := make([]byte, length)
	maximum := big.NewInt(int64(len(alphabet)))
	for index := range value {
		randomIndex, err := rand.Int(rand.Reader, maximum)
		if err != nil {
			return "", fmt.Errorf("generate random value: %w", err)
		}
		value[index] = alphabet[randomIndex.Int64()]
	}
	return string(value), nil
}
