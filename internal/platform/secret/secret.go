// Package secret encrypts small secrets kept in the database (such as a language model's API
// key) with a master key that is never stored there: it comes from CA_SECRET_KEY. AES-256-GCM,
// Go's standard library.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
)

// ErrNoKey is returned when there is no master key (CA_SECRET_KEY is not set).
var ErrNoKey = errors.New("secret: no master key is set (CA_SECRET_KEY)")

// Box seals and opens secrets with the master key. A nil *Box has no key and refuses both.
type Box struct{ aead cipher.AEAD }

// ParseKey reads a master key: 32 bytes, base64 (standard encoding). "" gives a nil Box.
func ParseKey(b64 string) (*Box, error) {
	if b64 == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(key) != 32 {
		return nil, errors.New("CA_SECRET_KEY must be 32 random bytes in base64 (for example from: openssl rand -base64 32)")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// Seal encrypts plain, bound to context (such as "llm_settings:<firm id>") so a sealed value
// copied to another row does not open. It returns the nonce followed by the ciphertext.
func (b *Box) Seal(plain []byte, context string) ([]byte, error) {
	if b == nil {
		return nil, ErrNoKey
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return b.aead.Seal(nonce, nonce, plain, []byte(context)), nil
}

// Open decrypts what Seal returned for the same context.
func (b *Box) Open(sealed []byte, context string) ([]byte, error) {
	if b == nil {
		return nil, ErrNoKey
	}
	n := b.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("secret: the sealed value is too short")
	}
	plain, err := b.aead.Open(nil, sealed[:n], sealed[n:], []byte(context))
	if err != nil {
		return nil, fmt.Errorf("secret: cannot open the value (was CA_SECRET_KEY changed?)")
	}
	return plain, nil
}
