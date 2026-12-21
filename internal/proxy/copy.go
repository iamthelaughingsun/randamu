package proxy

import (
	"bytes"
	"io"
	"net/http"
	"strings"
)

// captureBuffer stores up to limit bytes written through it and always
// reports a full write, so it can tee a response without affecting it.
type captureBuffer struct {
	buf   bytes.Buffer
	limit int
}

func newCaptureBuffer(limit int) *captureBuffer {
	return &captureBuffer{limit: limit}
}

func (c *captureBuffer) Write(p []byte) (int, error) {
	if remaining := c.limit - c.buf.Len(); remaining > 0 {
		if len(p) <= remaining {
			c.buf.Write(p)
		} else {
			c.buf.Write(p[:remaining])
		}
	}
	return len(p), nil
}

func (c *captureBuffer) Bytes() []byte { return c.buf.Bytes() }

// copyStream copies src to dst, flushing after every chunk so SSE responses
// reach the client immediately.
func copyStream(dst http.ResponseWriter, src io.Reader) (int64, error) {
	rc := http.NewResponseController(dst)
	buf := make([]byte, 32*1024)
	var total int64
	for {
		n, rerr := src.Read(buf)
		if n > 0 {
			written, werr := dst.Write(buf[:n])
			total += int64(written)
			if werr != nil {
				return total, werr
			}
			_ = rc.Flush()
		}
		if rerr == io.EOF {
			return total, nil
		}
		if rerr != nil {
			return total, rerr
		}
	}
}

var hopByHopHeaders = []string{
	"Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization",
	"Te", "Trailer", "Transfer-Encoding", "Upgrade",
}

func removeHopByHop(h http.Header) {
	for _, value := range h.Values("Connection") {
		for _, name := range strings.Split(value, ",") {
			if name = strings.TrimSpace(name); name != "" {
				h.Del(name)
			}
		}
	}
	for _, name := range hopByHopHeaders {
		h.Del(name)
	}
}

// forwardRequestHeaders clones the incoming headers, dropping hop-by-hop and
// headers we control ourselves. X-Goog-Upload-* headers are preserved for the
// Files API resumable upload protocol.
func forwardRequestHeaders(src http.Header) http.Header {
	dst := src.Clone()
	removeHopByHop(dst)
	dst.Del("Host")
	dst.Del("Content-Length")
	dst.Del("Expect")
	// Let the Go transport negotiate compression and decompress transparently.
	dst.Del("Accept-Encoding")
	return dst
}

// copyResponseHeaders forwards upstream headers to the client.
func copyResponseHeaders(dst, src http.Header) {
	clone := src.Clone()
	removeHopByHop(clone)
	for name, values := range clone {
		for _, value := range values {
			dst.Add(name, value)
		}
	}
}
