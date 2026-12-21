package secrets

import (
	"bytes"
	"testing"
)

func testKey(fill byte) []byte { return bytes.Repeat([]byte{fill}, KeySize) }

func TestRoundTrip(t *testing.T) {
	box, err := New(testKey(1))
	if err != nil {
		t.Fatal(err)
	}
	plaintext := []byte("AIzaSyExampleGeminiKey")
	ciphertext, err := box.Encrypt(plaintext)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ciphertext, plaintext) {
		t.Fatal("ciphertext contains the plaintext")
	}
	got, err := box.Decrypt(ciphertext)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("got %q, want %q", got, plaintext)
	}
}

func TestEncryptIsRandomized(t *testing.T) {
	box, _ := New(testKey(2))
	a, _ := box.Encrypt([]byte("same"))
	b, _ := box.Encrypt([]byte("same"))
	if bytes.Equal(a, b) {
		t.Fatal("two encryptions of the same plaintext are identical")
	}
}

func TestTamperedCiphertext(t *testing.T) {
	box, _ := New(testKey(3))
	ciphertext, _ := box.Encrypt([]byte("secret"))
	ciphertext[len(ciphertext)-1] ^= 0xff
	if _, err := box.Decrypt(ciphertext); err == nil {
		t.Fatal("expected authentication error")
	}
}

func TestWrongKey(t *testing.T) {
	box, _ := New(testKey(4))
	other, _ := New(testKey(5))
	ciphertext, _ := box.Encrypt([]byte("secret"))
	if _, err := other.Decrypt(ciphertext); err == nil {
		t.Fatal("expected error with a different key")
	}
}

func TestShortCiphertext(t *testing.T) {
	box, _ := New(testKey(6))
	if _, err := box.Decrypt([]byte("short")); err == nil {
		t.Fatal("expected error")
	}
}

func TestInvalidKeySize(t *testing.T) {
	if _, err := New([]byte("too-short")); err == nil {
		t.Fatal("expected error")
	}
}
