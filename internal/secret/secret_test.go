package secret

import (
	"bytes"
	"errors"
	"testing"
)

func TestBox(t *testing.T) {
	box, err := New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	sealed := box.Seal([]byte("client-secret"), IDPSecret, "acme")

	if got, err := box.Open(sealed, IDPSecret, "acme"); err != nil || string(got) != "client-secret" {
		t.Fatalf("Open() = %q, %v; want the plaintext", got, err)
	}
	if bytes.Contains(sealed, []byte("client-secret")) {
		t.Fatal("sealed value contains the plaintext")
	}
	if again := box.Seal([]byte("client-secret"), IDPSecret, "acme"); bytes.Equal(again, sealed) {
		t.Fatal("two seals of the same value are equal; the nonce is not random")
	}

	tampered := bytes.Clone(sealed)
	tampered[len(tampered)-1] ^= 1
	other, _ := New(bytes.Repeat([]byte{8}, 32))
	for name, open := range map[string]func() ([]byte, error){
		"other kind": func() ([]byte, error) { return box.Open(sealed, Cookie, "acme") },
		"other id":   func() ([]byte, error) { return box.Open(sealed, IDPSecret, "partner") },
		"tampered":   func() ([]byte, error) { return box.Open(tampered, IDPSecret, "acme") },
		"other key":  func() ([]byte, error) { return other.Open(sealed, IDPSecret, "acme") },
		"too short":  func() ([]byte, error) { return box.Open([]byte{1, 2}, IDPSecret, "acme") },
	} {
		if _, err := open(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: Open() error = %v, want ErrInvalid", name, err)
		}
	}

	moved, err := box.Reseal(sealed, other, IDPSecret, "acme")
	if err != nil {
		t.Fatalf("Reseal() error = %v", err)
	}
	if got, err := other.Open(moved, IDPSecret, "acme"); err != nil || string(got) != "client-secret" {
		t.Fatalf("Open() after Reseal = %q, %v; want the plaintext", got, err)
	}
	if again, err := box.Reseal(moved, other, IDPSecret, "acme"); err != nil || !bytes.Equal(again, moved) {
		t.Fatalf("Reseal() of a moved value = %v, want it unchanged", err)
	}

	if _, err := New([]byte("short")); err == nil {
		t.Error("New(short key) error = nil, want an error")
	}
}
