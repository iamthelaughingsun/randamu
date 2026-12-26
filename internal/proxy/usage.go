package proxy

import (
	"bytes"
	"encoding/json"
	"io"
	"time"
)

// useLLM frame/line size we are willing to keep while looking for usage
// metadata in a stream. Lines larger than this are dropped.
const maxUsageLine = 1 << 20

// usageTracker consumes a byte stream (SSE data lines or whole JSON messages)
// and remembers the last prompt/total token counts it saw. It never buffers
// more than one line and always accepts all input, so it can tee a stream
// without affecting it.
type usageTracker struct {
	now     func() time.Time
	first   time.Time
	last    time.Time
	pending []byte
	prompt  *int64
	total   *int64
}

// Write splits p into lines and parses each complete line for usage data.
func (u *usageTracker) Write(p []byte) (int, error) {
	u.pending = append(u.pending, p...)
	for {
		i := bytes.IndexByte(u.pending, '\n')
		if i < 0 {
			break
		}
		u.parseLine(u.pending[:i])
		u.pending = u.pending[i+1:]
	}
	if len(u.pending) > maxUsageLine {
		u.pending = u.pending[:0]
	}
	return len(p), nil
}

// Flush parses whatever is left without a trailing newline (e.g. the final
// SSE line or a WebSocket message).
func (u *usageTracker) Flush() {
	if len(u.pending) > 0 {
		u.parseLine(u.pending)
		u.pending = u.pending[:0]
	}
}

// ParseMessage parses one standalone JSON message (a WebSocket frame payload).
func (u *usageTracker) ParseMessage(payload []byte) {
	if !bytes.Contains(payload, []byte("usage")) {
		return
	}
	if prompt, total := parseUsage(payload); prompt != nil || total != nil {
		u.set(prompt, total)
	}
}

func (u *usageTracker) parseLine(line []byte) {
	line = bytes.TrimSpace(line)
	line = bytes.TrimPrefix(line, []byte("data:"))
	line = bytes.TrimSpace(line)
	if len(line) == 0 || line[0] != '{' {
		return
	}
	if u.now != nil && hasContent(line) {
		u.last = u.now()
		if u.first.IsZero() {
			u.first = u.last
		}
	}
	if !bytes.Contains(line, []byte("usage")) {
		return
	}
	if prompt, total := parseUsage(line); prompt != nil || total != nil {
		u.set(prompt, total)
	}
}

func (u *usageTracker) set(prompt, total *int64) {
	if prompt != nil {
		u.prompt = prompt
	}
	if total != nil {
		u.total = total
	}
}

// Usage returns the last seen prompt and total token counts.
func (u *usageTracker) Usage() (prompt, total *int64) { return u.prompt, u.total }

type usageMetadataBlock struct {
	PromptTokenCount *int64 `json:"promptTokenCount"`
	TotalTokenCount  *int64 `json:"totalTokenCount"`
}

type usageBlock struct {
	PromptTokens *int64 `json:"prompt_tokens"`
	TotalTokens  *int64 `json:"total_tokens"`
	InputTokens  *int64 `json:"input_tokens"`
	OutputTokens *int64 `json:"output_tokens"`
}

// tokens resolves the prompt/total token counts of one usage block, covering
// chat-completions (prompt_tokens), responses/realtime (input_tokens) and
// Gemini (promptTokenCount) naming.
func (u usageBlock) tokens() (prompt, total *int64) {
	if u.PromptTokens != nil || u.TotalTokens != nil {
		if u.PromptTokens != nil {
			return u.PromptTokens, u.TotalTokens
		}
		return u.InputTokens, u.TotalTokens
	}
	if u.InputTokens != nil || u.OutputTokens != nil {
		prompt = u.InputTokens
		if u.InputTokens != nil && u.OutputTokens != nil {
			sum := *u.InputTokens + *u.OutputTokens
			total = &sum
		}
		return prompt, total
	}
	return nil, nil
}

func (m usageMetadataBlock) tokens() (prompt, total *int64) {
	return m.PromptTokenCount, m.TotalTokenCount
}

// parseUsage extracts usage from a Gemini or OpenAI (chat, responses, realtime)
// JSON payload. It is shared by whole JSON responses, SSE chunks and
// WebSocket messages.
func parseUsage(body []byte) (prompt, total *int64) {
	var payload struct {
		UsageMetadata usageMetadataBlock `json:"usageMetadata"`
		Usage         usageBlock         `json:"usage"`
		Response      struct {
			UsageMetadata usageMetadataBlock `json:"usageMetadata"`
			Usage         usageBlock         `json:"usage"`
		} `json:"response"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return nil, nil
	}
	if prompt, total = payload.UsageMetadata.tokens(); prompt != nil || total != nil {
		return prompt, total
	}
	if prompt, total = payload.Usage.tokens(); prompt != nil || total != nil {
		return prompt, total
	}
	if prompt, total = payload.Response.UsageMetadata.tokens(); prompt != nil || total != nil {
		return prompt, total
	}
	return payload.Response.Usage.tokens()
}

// newUsageTee returns a reader that tees src into a fresh usageTracker. The
// returned tracker is updated as the reader is consumed.
func newUsageTee(src io.Reader) (io.Reader, *usageTracker) {
	tracker := &usageTracker{}
	return io.TeeReader(src, tracker), tracker
}
