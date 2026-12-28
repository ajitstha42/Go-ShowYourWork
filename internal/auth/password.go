// Package auth contains authentication primitives such as password hashing.
package auth

import (
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

const (
	MinPasswordLen = 8
	MaxPasswordLen = 72 // bcrypt only uses the first 72 bytes
	bcryptCost     = 12

	// DummyPasswordHash is a valid cost-12 bcrypt hash used during login when
	// the email does not exist, so unknown-email and wrong-password attempts
	// take roughly the same time.
	DummyPasswordHash = "$2a$12$RiOIy1xrAQfXLVATwR7G1.ZlEcactOUU9nUrpB5aVwK6G4aMms/.C"
)

var (
	ErrPasswordTooShort = errors.New("Password must be at least 8 characters.")
	ErrPasswordTooLong  = errors.New("Password must be at most 72 bytes.")
)

// ValidatePassword checks the length rules before hashing.
func ValidatePassword(password string) error {
	if len(password) < MinPasswordLen {
		return ErrPasswordTooShort
	}
	if len(password) > MaxPasswordLen {
		return ErrPasswordTooLong
	}
	return nil
}

// HashPassword validates password and returns a bcrypt hash at cost 12.
func HashPassword(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

// CheckPassword reports whether password matches the bcrypt hash.
func CheckPassword(password, hash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}
