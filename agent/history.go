package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Turn is one complete user/assistant exchange shown in the app history.
// Only displayable text is stored here, never tool calls or private context.
type Turn struct {
	Message   string  `json:"message"`
	Reply     string  `json:"reply"`
	UpdatedAt float64 `json:"updated_at"`
}

// History stores per-user conversations as a small JSON document under
// users/<id>/history.json. Ceiling: a single process writes one file per user
// under a mutex; per-user traffic is low, so a document store is enough and
// keeps the agent binary CGO-free for distroless.
type History struct {
	mu  sync.Mutex
	dir string
}

type historyFile struct {
	Conversations map[string][]Turn `json:"conversations"`
}

func NewHistory(dataDir string) *History {
	return &History{dir: filepath.Join(dataDir, "users")}
}

func (h *History) path(uid string) string {
	return filepath.Join(h.dir, uid, "history.json")
}

func (h *History) load(uid string) (historyFile, error) {
	out := historyFile{Conversations: map[string][]Turn{}}
	data, err := os.ReadFile(h.path(uid))
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &out); err != nil {
			return historyFile{Conversations: map[string][]Turn{}}, err
		}
	}
	if out.Conversations == nil {
		out.Conversations = map[string][]Turn{}
	}
	return out, nil
}

func (h *History) save(uid string, doc historyFile) error {
	dir := filepath.Join(h.dir, uid)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	path := h.path(uid)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (h *History) Append(uid, cid, message, reply string, ts float64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	doc, err := h.load(uid)
	if err != nil {
		return err
	}
	doc.Conversations[cid] = append(doc.Conversations[cid], Turn{Message: message, Reply: reply, UpdatedAt: ts})
	return h.save(uid, doc)
}

type conversationSummary struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	UpdatedAt float64 `json:"updated_at"`
	order     int
}

func conversationTitle(message string) string {
	title := strings.Join(strings.Fields(message), " ")
	runes := []rune(title)
	if len(runes) > 65 {
		title = strings.TrimRight(string(runes[:64]), " ") + "…"
	}
	return title
}

func (h *History) Conversations(uid string) ([]conversationSummary, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	doc, err := h.load(uid)
	if err != nil {
		return nil, err
	}
	out := make([]conversationSummary, 0, len(doc.Conversations))
	order := 0
	for cid, turns := range doc.Conversations {
		if len(turns) == 0 {
			continue
		}
		order++
		out = append(out, conversationSummary{
			ID:        cid,
			Title:     conversationTitle(turns[0].Message),
			UpdatedAt: turns[len(turns)-1].UpdatedAt,
			order:     order,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].order > out[j].order
	})
	return out, nil
}

func (h *History) Turns(uid, cid string) ([]Turn, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	doc, err := h.load(uid)
	if err != nil {
		return nil, err
	}
	turns := append([]Turn(nil), doc.Conversations[cid]...)
	return turns, nil
}

func (h *History) Clear(uid, cid string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	doc, err := h.load(uid)
	if err != nil {
		return err
	}
	delete(doc.Conversations, cid)
	return h.save(uid, doc)
}

func (h *History) Stats(uid string) (conversations, turns int, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	doc, err := h.load(uid)
	if err != nil {
		return 0, 0, err
	}
	for _, list := range doc.Conversations {
		if len(list) > 0 {
			conversations++
			turns += len(list)
		}
	}
	return conversations, turns, nil
}
