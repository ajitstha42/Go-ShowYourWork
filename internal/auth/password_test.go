package auth

import (
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestValidatePassword(t *testing.T) {
	tests := []struct {
		name     string
		password string
		wantErr  error
	}{
		{name: "minimum length", password: "12345678"},
		{name: "maximum length", password: strings.Repeat("a", MaxPasswordLen)},
		{name: "too short", password: "1234567", wantErr: ErrPasswordTooShort},
		{name: "too long", password: strings.Repeat("a", MaxPasswordLen+1), wantErr: ErrPasswordTooLong},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidatePassword(tt.password)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ValidatePassword() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestHashPassword(t *testing.T) {
	password := "correct horse battery"
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if hash == password {
		t.Fatal("hash equals plaintext password")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		t.Fatalf("CompareHashAndPassword: %v", err)
	}
	cost, err := bcrypt.Cost([]byte(hash))
	if err != nil {
		t.Fatalf("bcrypt.Cost: %v", err)
	}
	if cost != bcryptCost {
		t.Errorf("bcrypt cost = %d, want %d", cost, bcryptCost)
	}
}

func TestHashPasswordRejectsInvalid(t *testing.T) {
	for _, password := range []string{"short", strings.Repeat("a", MaxPasswordLen+1)} {
		hash, err := HashPassword(password)
		if err == nil {
			t.Fatalf("HashPassword(%q) error = nil, want error", password)
		}
		if hash != "" {
			t.Errorf("HashPassword(%q) returned hash for invalid password", password)
		}
	}
}

func TestCheckPassword(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("correct horse battery"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("GenerateFromPassword: %v", err)
	}

	if !CheckPassword("correct horse battery", string(hash)) {
		t.Errorf("CheckPassword returned false for the correct password")
	}
	if CheckPassword("wrong password", string(hash)) {
		t.Errorf("CheckPassword returned true for a wrong password")
	}
	if CheckPassword("anything", "not-a-bcrypt-hash") {
		t.Errorf("CheckPassword returned true for an invalid hash")
	}
}

func TestDummyPasswordHash(t *testing.T) {
	cost, err := bcrypt.Cost([]byte(DummyPasswordHash))
	if err != nil {
		t.Fatalf("DummyPasswordHash is not a valid bcrypt hash: %v", err)
	}
	if cost != bcryptCost {
		t.Errorf("DummyPasswordHash cost = %d, want %d", cost, bcryptCost)
	}
}
