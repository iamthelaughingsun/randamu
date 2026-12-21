package authkey

import (
	"bytes"
	"testing"
)

func TestGenerate(t *testing.T) {
	plaintext, hash, prefix, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	if len(plaintext) <= len(Prefix) || plaintext[:len(Prefix)] != Prefix {
		t.Fatalf("key %q does not start with %q", plaintext, Prefix)
	}
	if !bytes.Equal(hash, Hash(plaintext)) {
		t.Fatal("returned hash does not match Hash(plaintext)")
	}
	if len(hash) != 32 {
		t.Fatalf("hash length = %d, want 32", len(hash))
	}
	if prefix != plaintext[:len(Prefix)+8] {
		t.Fatalf("prefix %q is not the display prefix of %q", prefix, plaintext)
	}

	other, _, _, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	if other == plaintext {
		t.Fatal("two generated keys are identical")
	}
}

func TestHashIsStable(t *testing.T) {
	if !bytes.Equal(Hash("rnd_abc"), Hash("rnd_abc")) {
		t.Fatal("Hash is not deterministic")
	}
	if bytes.Equal(Hash("rnd_abc"), Hash("rnd_abd")) {
		t.Fatal("different keys hash to the same value")
	}
}
