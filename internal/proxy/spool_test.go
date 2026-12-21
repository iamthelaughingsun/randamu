package proxy

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

func readAll(t *testing.T, b *SpooledBody) string {
	t.Helper()
	rc, err := b.Reader()
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSpoolSmallStaysInMemory(t *testing.T) {
	b, err := Spool(strings.NewReader("hello"), 1024, 1024)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Cleanup()
	if b.file != nil {
		t.Fatal("small body spilled to disk")
	}
	if b.Size() != 5 {
		t.Fatalf("Size = %d", b.Size())
	}
	if got := readAll(t, b); got != "hello" {
		t.Fatalf("got %q", got)
	}
	// Replayable.
	if got := readAll(t, b); got != "hello" {
		t.Fatalf("second read got %q", got)
	}
}

func TestSpoolLargeSpillsAndReplays(t *testing.T) {
	payload := strings.Repeat("abcdefghij", 100) // 1000 bytes
	b, err := Spool(strings.NewReader(payload), 16, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if b.file == nil {
		t.Fatal("large body did not spill to disk")
	}
	name := b.file.Name()
	if _, err := os.Stat(name); err != nil {
		t.Fatalf("temp file missing: %v", err)
	}
	if got := readAll(t, b); got != payload {
		t.Fatal("first read mismatch")
	}
	if got := readAll(t, b); got != payload {
		t.Fatal("second read mismatch")
	}
	b.Cleanup()
	if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temp file not removed: %v", err)
	}
}

func TestSpoolTooLarge(t *testing.T) {
	_, err := Spool(strings.NewReader("123456789"), 4, 8)
	if !errors.Is(err, ErrBodyTooLarge) {
		t.Fatalf("err = %v, want ErrBodyTooLarge", err)
	}
}

func TestSpoolExactlyMax(t *testing.T) {
	b, err := Spool(strings.NewReader("12345678"), 4, 8)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Cleanup()
	if got := readAll(t, b); got != "12345678" {
		t.Fatalf("got %q", got)
	}
}

func TestSpoolEmpty(t *testing.T) {
	b, err := Spool(strings.NewReader(""), 4, 8)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Cleanup()
	if b.Size() != 0 || readAll(t, b) != "" {
		t.Fatal("empty body not handled")
	}
}
