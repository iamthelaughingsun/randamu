package proxy

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

var inFlight atomic.Int64

func InFlight() int64 { return inFlight.Load() }

type channelKey struct{}

// WithChannel marks a trusted internal caller. Do not infer this from client headers.
func WithChannel(ctx context.Context, channel string) context.Context {
	return context.WithValue(ctx, channelKey{}, channel)
}

func channelOf(r *http.Request) string {
	if channel, ok := r.Context().Value(channelKey{}).(string); ok {
		return channel
	}
	if isWebSocketUpgrade(r) {
		return "websocket"
	}
	return "api"
}

func attempt(id uuid.UUID, resp *http.Response, elapsed time.Duration) domain.Attempt {
	a := domain.Attempt{KeyID: id, LatencyMS: int(elapsed.Milliseconds())}
	if resp != nil {
		a.Status = resp.StatusCode
	}
	return a
}

var modelName = regexp.MustCompile(`^[a-zA-Z0-9._:/@+\-]{1,200}$`)

// Read only bounded JSON bodies, never retain prompts in the audit record.
func bodyModel(body *SpooledBody) string {
	if body.Size() == 0 || body.Size() > captureLimit {
		return ""
	}
	var payload struct {
		Model string `json:"model"`
	}
	var err error
	if body.file == nil {
		err = json.Unmarshal(body.mem, &payload)
	} else {
		err = json.NewDecoder(io.NewSectionReader(body.file, 0, body.Size())).Decode(&payload)
	}
	if err != nil || !modelName.MatchString(payload.Model) {
		return ""
	}
	return payload.Model
}

// Only content-bearing chunks count; role, lifecycle and usage events are not tokens.
func hasContent(line []byte) bool {
	var event struct {
		Type    string `json:"type"`
		Delta   string `json:"delta"`
		Choices []struct {
			Text  string `json:"text"`
			Delta struct {
				Content string `json:"content"`
			} `json:"delta"`
		} `json:"choices"`
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if json.Unmarshal(line, &event) != nil {
		return false
	}
	if event.Type == "response.output_text.delta" && event.Delta != "" {
		return true
	}
	for _, choice := range event.Choices {
		if choice.Text != "" || choice.Delta.Content != "" {
			return true
		}
	}
	for _, candidate := range event.Candidates {
		for _, part := range candidate.Content.Parts {
			if part.Text != "" {
				return true
			}
		}
	}
	return false
}

func (u *usageTracker) timing(start, end time.Time) (*int, *float64) {
	if u.first.IsZero() {
		return nil, nil
	}
	ms := int(u.first.Sub(start).Milliseconds())
	if u.prompt == nil || u.total == nil || *u.total <= *u.prompt+1 || !end.After(u.first) {
		return &ms, nil
	}
	rate := float64(*u.total-*u.prompt-1) / end.Sub(u.first).Seconds()
	return &ms, &rate
}
