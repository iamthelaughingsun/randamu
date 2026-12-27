package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	maxMessageChars = 8000
)

var userIDPattern = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

// Server implements the agent HTTP API.
type Server struct {
	cfg      Config
	log      *slog.Logger
	settings *settingsStore
	history  *History
	sandbox  *sandboxClient
	llm      *http.Client

	locksMu sync.Mutex
	locks   map[string]chan struct{}

	busyMu sync.Mutex
	busy   map[string]int

	runtimesMu sync.Mutex
	runtimes   map[string]bool
}

func NewServer(cfg Config, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	store, err := newSettingsStore(cfg.DataDir, cfg.LLMModel)
	if err != nil {
		store = &settingsStore{cur: defaultSettings(cfg.LLMModel)}
	}
	return &Server{
		cfg:      cfg,
		log:      log,
		settings: store,
		history:  NewHistory(cfg.DataDir),
		sandbox:  newSandboxClient(cfg.SandboxURL),
		llm:      &http.Client{},
		locks:    make(map[string]chan struct{}),
		busy:     make(map[string]int),
		runtimes: make(map[string]bool),
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /internal/settings", s.withGateway(s.handleGetSettings))
	mux.HandleFunc("PUT /internal/settings", s.withGateway(s.handlePutSettings))
	mux.HandleFunc("GET /internal/users/{uid}", s.withGateway(s.handleInternalUser))
	mux.HandleFunc("GET /agent/v1/conversations", s.handleConversations)
	mux.HandleFunc("GET /agent/v1/conversations/{conversation_id}", s.handleConversation)
	mux.HandleFunc("POST /agent/v1/chat", s.handleChat)
	mux.HandleFunc("POST /agent/v1/reset", s.handleReset)
	mux.HandleFunc("GET /agent/v1/files", s.handleFiles)
	mux.HandleFunc("GET /agent/v1/files/{path...}", s.handleDownload)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}

func (s *Server) withGateway(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.LLMKey == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		supplied := r.Header.Get("Authorization")
		expected := "Bearer " + s.cfg.LLMKey
		if subtle.ConstantTimeCompare([]byte(supplied), []byte(expected)) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

// userID validates X-User-ID and returns the canonical UUID string.
func userID(r *http.Request) (string, bool) {
	raw := r.Header.Get("X-User-ID")
	if !userIDPattern.MatchString(raw) {
		return "", false
	}
	parsed, err := uuid.Parse(raw)
	if err != nil {
		return "", false
	}
	return strings.ToLower(parsed.String()), true
}

func validConversationID(raw string) bool {
	if raw == "" || raw == "main" {
		return true
	}
	if len(raw) != 36 || !userIDPattern.MatchString(raw) {
		return false
	}
	_, err := uuid.Parse(raw)
	return err == nil
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, _ *http.Request) {
	s.runtimesMu.Lock()
	runtimes := len(s.runtimes)
	s.runtimesMu.Unlock()
	s.busyMu.Lock()
	busyUsers := len(s.busy)
	for _, n := range s.busy {
		if n <= 0 {
			busyUsers--
		}
	}
	s.busyMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": s.settings.Get(),
		"runtimes": runtimes,
		"busy":     busyUsers,
	})
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 4097))
	if err != nil || len(data) > 4096 {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	next, err := parseSettings(data, s.cfg.LLMModel)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := s.settings.Set(next); err != nil {
		s.log.Error("save agent settings failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, next)
}

func (s *Server) handleInternalUser(w http.ResponseWriter, r *http.Request) {
	parsed, err := uuid.Parse(r.PathValue("uid"))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid user id")
		return
	}
	uid := parsed.String()
	conversations, turns, err := s.history.Stats(uid)
	if err != nil {
		s.log.Error("agent history stats failed", "user_id", uid, "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	ws, err := s.workspace(uid)
	if err != nil {
		s.log.Error("agent workspace unavailable", "user_id", uid, "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	files, bytes, err := workspaceStats(ws)
	if err != nil {
		s.log.Error("agent workspace stats failed", "user_id", uid, "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"conversations": conversations, "turns": turns, "files": files, "bytes": int(bytes)})
}

func (s *Server) handleConversations(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing user identity")
		return
	}
	items, err := s.history.Conversations(uid)
	if err != nil {
		s.log.Error("agent history read failed", "user_id", uid, "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if items == nil {
		items = []conversationSummary{}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, map[string]any{"model": s.settings.Get().Model, "conversations": items})
}

type historyMessage struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

func (s *Server) handleConversation(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing user identity")
		return
	}
	cid := r.PathValue("conversation_id")
	if !validConversationID(cid) {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	if cid == "" {
		cid = "main"
	}
	turns, err := s.history.Turns(uid, cid)
	if err != nil {
		s.log.Error("agent history read failed", "user_id", uid, "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	messages := make([]historyMessage, 0, len(turns)*2)
	for _, t := range turns {
		messages = append(messages,
			historyMessage{Role: "user", Text: t.Message},
			historyMessage{Role: "assistant", Text: t.Reply},
		)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, map[string]any{"messages": messages})
}

type chatRequest struct {
	Message        string `json:"message"`
	ConversationID string `json:"conversation_id"`
}

type resetRequest struct {
	ConversationID string `json:"conversation_id"`
}

func decodeStrict(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing data")
	}
	return nil
}

func runeLen(s string) int { return len([]rune(s)) }

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing user identity")
		return
	}
	var req chatRequest
	if err := decodeStrict(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	if req.ConversationID == "" {
		req.ConversationID = "main"
	}
	if runeLen(req.Message) < 1 || runeLen(req.Message) > maxMessageChars || strings.TrimSpace(req.Message) == "" ||
		!validConversationID(req.ConversationID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}

	ctx := r.Context()
	started := time.Now()
	lock := s.userLock(uid)
	select {
	case lock <- struct{}{}:
	case <-ctx.Done():
		writeError(w, 499, "client disconnected")
		return
	}
	s.markBusy(uid, 1)
	defer func() {
		<-lock
		s.markBusy(uid, -1)
	}()

	ws, err := s.workspace(uid)
	if err != nil {
		s.log.Error("agent workspace unavailable", "user_id", uid, "error", err)
		writeError(w, http.StatusBadGateway, "agent backend is unavailable")
		return
	}
	s.markRuntime(uid)
	settings := s.settings.Get()
	if ctx.Err() != nil {
		writeError(w, 499, "client disconnected")
		return
	}
	history, err := s.history.Turns(uid, req.ConversationID)
	if err != nil {
		s.log.Error("agent history read failed", "user_id", uid, "error", err)
		writeError(w, http.StatusBadGateway, "agent backend is unavailable")
		return
	}
	runCtx, cancel := context.WithTimeout(ctx, s.cfg.RequestTimeout)
	defer cancel()
	reply, toolsUsed, err := s.runAgent(runCtx, uid, ws, settings, history, req.Message)
	if err != nil {
		if ctx.Err() != nil {
			writeError(w, 499, "client disconnected")
			return
		}
		s.log.Error("agent run failed", "user_id", uid, "error", err)
		writeError(w, http.StatusBadGateway, "agent could not complete the request")
		return
	}
	if strings.TrimSpace(reply) == "" {
		s.log.Error("agent returned empty response", "user_id", uid)
		writeError(w, http.StatusBadGateway, "agent returned an empty response")
		return
	}
	if err := s.history.Append(uid, req.ConversationID, req.Message, reply, float64(time.Now().UnixMilli())/1000); err != nil {
		s.log.Error("agent history save failed", "user_id", uid, "error", err)
		writeError(w, http.StatusBadGateway, "agent backend is unavailable")
		return
	}
	if toolsUsed == nil {
		toolsUsed = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"reply":           reply,
		"tools_used":      toolsUsed,
		"conversation_id": req.ConversationID,
		"duration_ms":     time.Since(started).Milliseconds(),
	})
}

func (s *Server) handleReset(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing user identity")
		return
	}
	var req resetRequest
	if err := decodeStrict(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	if req.ConversationID == "" {
		req.ConversationID = "main"
	}
	if !validConversationID(req.ConversationID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	ctx := r.Context()
	lock := s.userLock(uid)
	select {
	case lock <- struct{}{}:
	case <-ctx.Done():
		writeError(w, 499, "client disconnected")
		return
	}
	defer func() { <-lock }()

	ws, err := s.workspace(uid)
	if err != nil {
		s.log.Error("agent workspace unavailable", "user_id", uid, "error", err)
		writeError(w, http.StatusBadGateway, "agent backend is unavailable")
		return
	}
	s.markRuntime(uid)
	if err := s.history.Clear(uid, req.ConversationID); err != nil {
		s.log.Error("agent session reset failed", "user_id", uid, "error", err)
		writeError(w, http.StatusBadGateway, "agent backend is unavailable")
		return
	}
	_ = ws
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing user identity")
		return
	}
	ws, err := s.workspace(uid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	items, err := listWorkspaceFiles(ws, 500)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if items == nil {
		items = []fileEntry{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing user identity")
		return
	}
	ws, err := s.workspace(uid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	rel := r.PathValue("path")
	safe, err := safeRel(rel)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}
	if internalFile(safe) {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	target, err := secureJoin(ws, safe)
	if err != nil {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	info, err := os.Stat(target)
	if err != nil || !info.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	file, err := os.Open(target)
	if err != nil {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	defer file.Close()
	if cd := mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(target)}); cd != "" {
		w.Header().Set("Content-Disposition", cd)
	}
	http.ServeContent(w, r, filepath.Base(target), info.ModTime(), file)
}

func (s *Server) userLock(uid string) chan struct{} {
	s.locksMu.Lock()
	defer s.locksMu.Unlock()
	lock, ok := s.locks[uid]
	if !ok {
		lock = make(chan struct{}, 1)
		s.locks[uid] = lock
	}
	return lock
}

func (s *Server) markBusy(uid string, delta int) {
	s.busyMu.Lock()
	defer s.busyMu.Unlock()
	s.busy[uid] += delta
	if s.busy[uid] <= 0 {
		delete(s.busy, uid)
	}
}

func (s *Server) markRuntime(uid string) {
	s.runtimesMu.Lock()
	s.runtimes[uid] = true
	s.runtimesMu.Unlock()
}
