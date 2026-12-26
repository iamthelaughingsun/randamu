package proxy

import (
	"io"
	"strings"
	"testing"
	"time"
)

func TestStreamingTimingIgnoresMetadata(t *testing.T) {
	start := time.Unix(100, 0)
	now := start
	u := usageTracker{now: func() time.Time { return now }}
	io.WriteString(&u, "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n")
	now = start.Add(150 * time.Millisecond)
	io.WriteString(&u, `data: {"choices":[{"delta":{"content":"a`)
	io.WriteString(&u, "bc\"}}]}\n")
	if ms, rate := u.timing(start, u.last); ms == nil || *ms != 150 || rate != nil {
		t.Fatalf("expected TTFT 150 and unknown rate, got %v %v", ms, rate)
	}
	now = now.Add(500 * time.Millisecond)
	io.WriteString(&u, `data: {"choices":[{"delta":{"content":"def"}}]}`+"\n")
	now = now.Add(time.Second)
	io.WriteString(&u, `data: {"usage":{"prompt_tokens":8,"total_tokens":13}}`)
	u.Flush()
	ms, rate := u.timing(start, u.last)
	if ms == nil || *ms != 150 || rate == nil || *rate != 8 {
		t.Fatalf("expected TTFT 150 and 8 tokens/s, got %v %v", ms, rate)
	}
}

func TestModelExtractionPreservesReplay(t *testing.T) {
	const payload = `{"messages":[{"model":"not-the-model"}],"model":"org/model:free"}`
	for _, limit := range []int64{0, 1024} {
		body, err := Spool(strings.NewReader(payload), limit, 1024)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(body.Cleanup)
		if model := bodyModel(body); model != "org/model:free" {
			t.Fatalf("wrong model: %q", model)
		}
		r, err := body.Reader()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(r)
		r.Close()
		if err != nil || string(got) != payload {
			t.Fatalf("replay: %q, %v", got, err)
		}
	}
}
