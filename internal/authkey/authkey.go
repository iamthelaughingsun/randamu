// Package authkey generates and hashes the client API keys issued by randamu.
package authkey

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
)

// Prefix identifies randamu-issued keys.
const Prefix = "rnd_"

// Generate returns a new random API key, its SHA-256 hash and a short prefix
// suitable for display in listings.
func Generate() (plaintext string, hash []byte, displayPrefix string, err error) {
	raw := make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		return "", nil, "", fmt.Errorf("read random: %w", err)
	}
	plaintext = Prefix + base64.RawURLEncoding.EncodeToString(raw)
	return plaintext, Hash(plaintext), plaintext[:len(Prefix)+8], nil
}

// Hash returns the SHA-256 digest of a client API key. Only hashes are stored.
func Hash(key string) []byte {
	sum := sha256.Sum256([]byte(key))
	return sum[:]
}
