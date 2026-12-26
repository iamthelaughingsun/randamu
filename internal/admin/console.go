package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"randamu/internal/httpapi"
	"randamu/internal/store"
)

type ConsoleStore interface {
	AccountsStore
	ContentStore
	MetricsStore
	PoolOpsStore
	AlertsStore
	PricingStore
	GameOverview(context.Context) (json.RawMessage, error)
	SaveGameSettings(context.Context, store.GameSettings) error
	AwardScarf(context.Context, uuid.UUID, string) error
}

func (h *Handler) registerConsole() {
	h.registerAccounts()
	h.registerContent()
	h.registerMetrics()
	h.registerPoolOps()
	h.registerPricing()
	h.registerAlerts()
	h.route("GET /admin/v1/game", "support", h.gameOverview)
	h.route("PUT /admin/v1/game", "admin", h.updateGame)
	h.route("PUT /admin/v1/game/{id}", "admin", h.awardScarf)
	h.route("GET /admin/v1/agent", "admin", h.agentConsole)
	h.route("PUT /admin/v1/agent", "owner", h.agentConsole)
	h.route("GET /admin/v1/agent/users/{id}", "admin", h.agentConsole)
}

func (h *Handler) gameOverview(w http.ResponseWriter, r *http.Request) {
	data, err := h.store.GameOverview(r.Context())
	if err != nil {
		h.internal(w, "game overview", err)
		return
	}
	httpapi.WriteJSON(w, 200, data)
}

func (h *Handler) updateGame(w http.ResponseWriter, r *http.Request) {
	var game store.GameSettings
	if httpapi.ReadJSON(w, r, &game) != nil || len(game.Gear) != 5 || game.Gear[0].Level != 1 {
		httpapi.WriteError(w, 400, "Нужно пять комплектов, первый доступен с уровня 1.")
		return
	}
	previous := store.Gear{}
	for i := range game.Gear {
		item := &game.Gear[i]
		item.Title = strings.TrimSpace(item.Title)
		if item.Title == "" || utf8.RuneCountInString(item.Title) > 30 || item.Level <= previous.Level || item.Level > 10000 || item.Bonus < previous.Bonus || item.Bonus > 10000 {
			httpapi.WriteError(w, 400, "Проверьте названия, порядок уровней и бонусов.")
			return
		}
		previous = *item
	}
	if err := h.store.SaveGameSettings(r.Context(), game); err != nil {
		h.internal(w, "save game settings", err)
		return
	}
	httpapi.WriteJSON(w, 200, game)
}

func (h *Handler) awardScarf(w http.ResponseWriter, r *http.Request) {
	id, ok := h.pathID(w, r)
	if !ok {
		return
	}
	var input struct {
		Scarf *string `json:"scarf"`
	}
	if httpapi.ReadJSON(w, r, &input) != nil || input.Scarf == nil {
		httpapi.WriteError(w, 400, "scarf required")
		return
	}
	switch *input.Scarf {
	case "", "gold", "mint", "pink":
	default:
		httpapi.WriteError(w, 400, "unknown cosmetic")
		return
	}
	err := h.store.AwardScarf(r.Context(), id, *input.Scarf)
	if errors.Is(err, store.ErrNotFound) {
		httpapi.WriteError(w, 404, "У пользователя нет персонажа.")
	} else if err != nil {
		h.internal(w, "award scarf", err)
	} else {
		w.WriteHeader(204)
	}
}

// SetAgent connects the console to the private service, never to a user-provided URL.
func (h *Handler) SetAgent(baseURL, key string) {
	h.agentURL = strings.TrimRight(baseURL, "/")
	h.agentKey = key
}

func (h *Handler) agentConsole(w http.ResponseWriter, r *http.Request) {
	if h.agentURL == "" || h.agentKey == "" {
		httpapi.WriteError(w, 503, "Сервис агента не настроен.")
		return
	}
	path := "/internal/settings"
	if r.PathValue("id") != "" {
		id, ok := h.pathID(w, r)
		if !ok {
			return
		}
		path = "/internal/users/" + id.String()
	}
	var body io.Reader
	if r.Method == http.MethodPut {
		body = http.MaxBytesReader(w, r.Body, 4096)
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, h.agentURL+path, body)
	if err != nil {
		httpapi.WriteError(w, 503, "Некорректный адрес агента.")
		return
	}
	req.Header.Set("Authorization", "Bearer "+h.agentKey)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		httpapi.WriteError(w, 502, "Агент недоступен.")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == 422 {
		httpapi.WriteError(w, 400, "Проверьте модель, размер контекста и параметры генерации.")
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16384))
	if err != nil || resp.StatusCode != 200 || !json.Valid(data) {
		httpapi.WriteError(w, 502, "Не удалось получить данные агента.")
		return
	}
	httpapi.WriteJSON(w, 200, json.RawMessage(data))
}
