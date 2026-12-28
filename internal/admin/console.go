package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"randamu/internal/httpapi"
)

type ConsoleStore interface {
	AccountsStore
	ContentStore
	MetricsStore
	PoolOpsStore
	AlertsStore
	PricingStore
}

func (h *Handler) registerConsole() {
	h.registerAccounts()
	h.registerContent()
	h.registerMetrics()
	h.registerPoolOps()
	h.registerPricing()
	h.registerAlerts()
	h.route("GET /admin/v1/agent", "admin", h.agentConsole)
	h.route("PUT /admin/v1/agent", "owner", h.agentConsole)
	h.route("GET /admin/v1/agent/users/{id}", "admin", h.agentConsole)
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
