// Package secrets provides authenticated encryption for upstream API keys
// stored in the database.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
)

// KeySize is the required AES-256 key length.
const KeySize = 32

// Box encrypts and decrypts short secrets with AES-256-GCM. The nonce is
// prepended to the ciphertext.
type Box struct {
	aead cipher.AEAD
}

// New validates the key and returns a Box.
func New(key []byte) (*Box, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("encryption key must be %d bytes, got %d", KeySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("new cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("new gcm: %w", err)
	}
	return &Box{aead: aead}, nil
}

// Encrypt returns nonce||ciphertext||tag for plaintext.
func (b *Box) Encrypt(plaintext []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("read nonce: %w", err)
	}
	return b.aead.Seal(nonce, nonce, plaintext, nil), nil
}

// Decrypt reverses Encrypt and authenticates the ciphertext.
func (b *Box) Decrypt(ciphertext []byte) ([]byte, error) {
	ns := b.aead.NonceSize()
	if len(ciphertext) < ns+b.aead.Overhead() {
		return nil, errors.New("ciphertext too short")
	}
	nonce, payload := ciphertext[:ns], ciphertext[ns:]
	plaintext, err := b.aead.Open(nil, nonce, payload, nil)
	if err != nil {
		return nil, errors.New("decrypt: authentication failed")
	}
	return plaintext, nil
}
