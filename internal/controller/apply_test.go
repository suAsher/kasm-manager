package controller

import "testing"

func TestGeneratePasswordRejectsInvalidLength(t *testing.T) {
	if _, err := generatePassword(0); err == nil {
		t.Fatal("expected invalid password length to fail")
	}
}

func TestGeneratePasswordUsesAllowedAlphabet(t *testing.T) {
	password, err := generatePassword(24)
	if err != nil {
		t.Fatalf("generatePassword() error = %v", err)
	}
	if len(password) != 24 {
		t.Fatalf("password length = %d", len(password))
	}
	for _, character := range password {
		if !containsRune(passwordAlphabet, character) {
			t.Fatalf("password contains disallowed character %q", character)
		}
	}
}

func containsRune(value string, target rune) bool {
	for _, character := range value {
		if character == target {
			return true
		}
	}
	return false
}
