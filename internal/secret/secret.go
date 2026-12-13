// Package secret encrypts small values (stored secrets, cookie contents) with
// AES-256-GCM. The main key is never used directly: every kind of secret has
// its own key, made from the main key with HKDF (design 9.1).
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
)

// Kind is a kind of secret. Each has its own key.
type Kind string

// The kinds of secrets. A new kind must also be added to kinds.
const (
	ClusterURI    Kind = "cluster-uri"
	IDPSecret     Kind = "idp-client-secret" //nolint:gosec // G101: the name of a kind, not a secret
	Authenticator Kind = "authenticator"
	Cookie        Kind = "cookie"
	SMTPPassword  Kind = "smtp-password"
	// ServiceAccount is the Google key file for group sync.
	ServiceAccount Kind = "google-service-account"
	// OTelHeaders are the headers sent to the OpenTelemetry collector.
	OTelHeaders Kind = "otel-headers"
	// QueryResult is what an approved query returned, kept for a short time.
	QueryResult Kind = "query-result"
)

var kinds = []Kind{ClusterURI, IDPSecret, Authenticator, Cookie, SMTPPassword, ServiceAccount, OTelHeaders, QueryResult}

// ErrInvalid means a value was not made by Seal with the same key, kind and
// id, or was changed.
var ErrInvalid = errors.New("secret: invalid or tampered value")

// Box encrypts and decrypts with one main key. It is safe for concurrent use.
type Box struct {
	aead map[Kind]cipher.AEAD // never changed after New
}

// New returns a Box for a 32-byte main key.
func New(key []byte) (*Box, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("secret: the key has %d bytes, want 32", len(key))
	}
	b := &Box{aead: map[Kind]cipher.AEAD{}}
	for _, kind := range kinds {
		derived, err := hkdf.Key(sha256.New, key, nil, "leasegate "+string(kind), 32)
		if err != nil {
			return nil, err
		}
		block, err := aes.NewCipher(derived)
		if err != nil {
			return nil, err
		}
		if b.aead[kind], err = cipher.NewGCM(block); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// Seal encrypts plaintext. id binds the result to its owner, so a value copied
// to another cluster, user or cookie cannot be opened there.
func (b *Box) Seal(plaintext []byte, kind Kind, id string) []byte {
	aead := b.aead[kind]
	nonce := make([]byte, aead.NonceSize())
	rand.Read(nonce) // never fails: crypto/rand.Read panics instead of returning an error
	return aead.Seal(nonce, nonce, plaintext, []byte(id))
}

// Open decrypts a value made by Seal with the same kind and id.
func (b *Box) Open(sealed []byte, kind Kind, id string) ([]byte, error) {
	aead := b.aead[kind]
	n := aead.NonceSize()
	if len(sealed) < n {
		return nil, ErrInvalid
	}
	plaintext, err := aead.Open(nil, sealed[:n], sealed[n:], []byte(id))
	if err != nil {
		return nil, ErrInvalid
	}
	return plaintext, nil
}

// Reseal moves a sealed value to the key of to, without giving the plaintext to
// the caller. A value that is already sealed with that key stays as it is.
func (b *Box) Reseal(sealed []byte, to *Box, kind Kind, id string) ([]byte, error) {
	if _, err := to.Open(sealed, kind, id); err == nil {
		return sealed, nil
	}
	plaintext, err := b.Open(sealed, kind, id)
	if err != nil {
		return nil, err
	}
	return to.Seal(plaintext, kind, id), nil
}
