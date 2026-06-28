package platform

import (
	"fmt"
	"strings"
	"unicode"
)

const (
	minCustomCredentialPasswordLength = 8
	maxCustomCredentialPasswordLength = 128
)

func NormalizeWorkspaceCredentials(
	credentials WorkspaceCredentialInput,
) (WorkspaceCredentialInput, error) {
	mode := strings.TrimSpace(string(credentials.Mode))
	password := strings.TrimSpace(credentials.Password)

	if mode == "" && password != "" {
		mode = string(CredentialModeCustom)
	}
	if mode == "" {
		mode = string(CredentialModeRandom)
	}

	switch {
	case strings.EqualFold(mode, string(CredentialModeRandom)):
		if password != "" {
			return WorkspaceCredentialInput{}, fmt.Errorf(
				"%w: random credential mode must not include a password",
				ErrInvalid,
			)
		}
		return WorkspaceCredentialInput{Mode: CredentialModeRandom}, nil
	case strings.EqualFold(mode, string(CredentialModeCustom)):
		if err := validateCustomCredentialPassword(password); err != nil {
			return WorkspaceCredentialInput{}, err
		}
		return WorkspaceCredentialInput{
			Mode:     CredentialModeCustom,
			Password: password,
		}, nil
	default:
		return WorkspaceCredentialInput{}, fmt.Errorf(
			"%w: unsupported credential mode %q",
			ErrInvalid,
			mode,
		)
	}
}

func validateCustomCredentialPassword(password string) error {
	if len(password) < minCustomCredentialPasswordLength ||
		len(password) > maxCustomCredentialPasswordLength {
		return fmt.Errorf(
			"%w: custom credential password must be between %d and %d characters",
			ErrInvalid,
			minCustomCredentialPasswordLength,
			maxCustomCredentialPasswordLength,
		)
	}
	for _, character := range password {
		if unicode.IsControl(character) {
			return fmt.Errorf(
				"%w: custom credential password must not contain control characters",
				ErrInvalid,
			)
		}
	}
	return nil
}
