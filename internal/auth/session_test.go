package auth

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"testing"
)

func TestNewSessionToken(t *testing.T) {
	token, hash, err := NewSessionToken()
	if err != nil {
		t.Fatalf("NewSessionToken: %v", err)
	}

	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		t.Fatalf("token is not raw URL-safe base64: %v", err)
	}
	if len(raw) != 32 {
		t.Errorf("decoded token length = %d, want 32", len(raw))
	}
	if len(token) != 43 {
		t.Errorf("token length = %d, want 43", len(token))
	}
	if !bytes.Equal(hash, HashSessionToken(token)) {
		t.Errorf("returned hash does not match HashSessionToken(token)")
	}
	if bytes.Equal(hash, []byte(token)) {
		t.Errorf("hash equals raw token")
	}

	token2, _, err := NewSessionToken()
	if err != nil {
		t.Fatalf("NewSessionToken: %v", err)
	}
	if token == token2 {
		t.Errorf("two tokens are identical")
	}
}

func TestHashSessionToken(t *testing.T) {
	got := HashSessionToken("abc")
	want := sha256.Sum256([]byte("abc"))
	if !bytes.Equal(got, want[:]) {
		t.Errorf("HashSessionToken = %x, want %x", got, want)
	}
	if len(got) != sha256.Size {
		t.Errorf("hash length = %d, want %d", len(got), sha256.Size)
	}
}
