package proxy

import (
	"bytes"
	"errors"
	"io"
	"os"
)

// ErrBodyTooLarge is returned when a request body exceeds the configured cap.
var ErrBodyTooLarge = errors.New("request body too large")

// SpooledBody keeps a request body in memory when it is small and spills it to
// a temporary file otherwise. It can be replayed for every retry attempt.
type SpooledBody struct {
	mem  []byte
	file *os.File
	size int64
}

// Spool reads r completely, buffering up to memLimit bytes in memory and the
// rest in a temp file. It fails with ErrBodyTooLarge past max bytes.
func Spool(r io.Reader, memLimit, max int64) (*SpooledBody, error) {
	if r == nil {
		return &SpooledBody{}, nil
	}
	if memLimit < 0 {
		memLimit = 0
	}
	if max < 0 {
		max = 0
	}

	b := &SpooledBody{}
	limited := io.LimitReader(r, max+1)
	buf := make([]byte, 32*1024)
	var mem bytes.Buffer
	var file *os.File
	var size int64

	discard := func() {
		if file != nil {
			name := file.Name()
			_ = file.Close()
			_ = os.Remove(name)
		}
	}

	for {
		n, err := limited.Read(buf)
		if n > 0 {
			size += int64(n)
			if size > max {
				discard()
				return nil, ErrBodyTooLarge
			}
			if file == nil && int64(mem.Len())+int64(n) <= memLimit {
				mem.Write(buf[:n])
			} else {
				if file == nil {
					f, ferr := os.CreateTemp("", "randomu-body-*")
					if ferr != nil {
						return nil, ferr
					}
					file = f
					if _, werr := file.Write(mem.Bytes()); werr != nil {
						discard()
						return nil, werr
					}
					mem.Reset()
				}
				if _, werr := file.Write(buf[:n]); werr != nil {
					discard()
					return nil, werr
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			discard()
			return nil, err
		}
	}

	if file != nil {
		b.file = file
	} else {
		b.mem = mem.Bytes()
	}
	b.size = size
	return b, nil
}

// Size is the number of bytes of the original body.
func (b *SpooledBody) Size() int64 { return b.size }

// Reader returns an independent reader over the body, valid for replay.
func (b *SpooledBody) Reader() (io.ReadCloser, error) {
	if b.file == nil {
		return io.NopCloser(bytes.NewReader(b.mem)), nil
	}
	return os.Open(b.file.Name())
}

// Cleanup removes the temporary file, if any.
func (b *SpooledBody) Cleanup() {
	if b.file != nil {
		name := b.file.Name()
		_ = b.file.Close()
		_ = os.Remove(name)
		b.file = nil
	}
}
