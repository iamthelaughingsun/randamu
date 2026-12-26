package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"randamu/internal/audit"
	"randamu/internal/httpapi"
	"randamu/internal/proxy"
	"randamu/internal/store"
)

type AlertsStore interface {
	AlertSettings(context.Context) (store.AlertSettings, error)
	SaveAlertSettings(context.Context, store.AlertSettings) error
	AlertProviders(context.Context) ([]store.AlertProvider, error)
	AlertDigest(context.Context) (store.AlertDigest, error)
	ClaimAlert(context.Context, int64, string) (bool, error)
	CompleteAlert(context.Context, int64, string, time.Time) error
}

type alertRuntime struct {
	mu       sync.Mutex
	token    string
	owners   []int64
	enabled  bool
	nextTest time.Time
}

func (h *Handler) registerAlerts() {
	h.route("GET /admin/v1/alerts", "admin", h.getAlerts)
	h.route("PUT /admin/v1/alerts", "owner", h.putAlerts)
	h.route("POST /admin/v1/alerts/test", "owner", h.testAlerts)
}

func (a *alertRuntime) ready() bool { return a.token != "" && len(a.owners) != 0 }

func (h *Handler) getAlerts(w http.ResponseWriter, r *http.Request) {
	a := &h.alerts
	a.mu.Lock()
	defer a.mu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	settings, err := h.store.AlertSettings(ctx)
	if err != nil {
		httpapi.WriteError(w, 503, "Настройки недоступны")
		return
	}
	a.enabled = settings.Enabled
	httpapi.WriteJSON(w, 200, struct {
		store.AlertSettings
		Ready      bool `json:"ready"`
		Recipients int  `json:"recipients"`
	}{settings, a.ready(), len(a.owners)})
}

func validAlertSettings(s store.AlertSettings) bool {
	t, err := time.Parse("15:04", s.DigestUTC)
	return err == nil && t.Format("15:04") == s.DigestUTC && s.Threshold >= 1 && s.Threshold <= 100
}

func (h *Handler) putAlerts(w http.ResponseWriter, r *http.Request) {
	var s store.AlertSettings
	if httpapi.ReadJSON(w, r, &s) != nil || !validAlertSettings(s) {
		httpapi.WriteError(w, 400, "Укажите порог 1–100 % и время ЧЧ:ММ (UTC)")
		return
	}
	a := &h.alerts
	a.mu.Lock()
	defer a.mu.Unlock()
	if s.Enabled && !a.ready() {
		httpapi.WriteError(w, 409, "Не настроены бот или владельцы Telegram")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := h.store.SaveAlertSettings(ctx, s); err != nil {
		httpapi.WriteError(w, 503, "Настройки не сохранены")
		return
	}
	a.enabled = s.Enabled
	httpapi.WriteJSON(w, 200, s)
}

func (h *Handler) testAlerts(w http.ResponseWriter, r *http.Request) {
	a := &h.alerts
	a.mu.Lock()
	if !a.ready() {
		a.mu.Unlock()
		httpapi.WriteError(w, 409, "Не настроены бот или владельцы Telegram")
		return
	}
	if time.Now().Before(a.nextTest) {
		a.mu.Unlock()
		httpapi.WriteError(w, 429, "Проверка доступна раз в минуту")
		return
	}
	a.nextTest = time.Now().Add(time.Minute)
	token, owners := a.token, a.owners
	a.mu.Unlock()
	sent := 0
	for _, id := range owners {
		if sendAlert(r.Context(), token, id, "Randamu: проверка уведомлений. Бот может отправлять вам сообщения.") {
			sent++
		}
	}
	if sent != len(owners) {
		httpapi.WriteError(w, 502, fmt.Sprintf("Доставлено: %d из %d. Проверьте токен и откройте диалог с ботом.", sent, len(owners)))
		return
	}
	httpapi.WriteJSON(w, 200, map[string]int{"sent": sent})
}

var alertClient = &http.Client{
	Timeout:       8 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Never log transport errors: Telegram puts the token in the URL.
func sendAlert(ctx context.Context, token string, id int64, text string) bool {
	form := url.Values{"chat_id": {strconv.FormatInt(id, 10)}, "text": {text}, "disable_web_page_preview": {"true"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.telegram.org/bot"+token+"/sendMessage", strings.NewReader(form.Encode()))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := alertClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var result struct{ OK bool }
	return resp.StatusCode == 200 && json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result) == nil && result.OK
}

func alertOwners(ids []int64) []int64 {
	var owners []int64
	for _, id := range ids {
		if id > 0 && !slices.Contains(owners, id) {
			owners = append(owners, id)
		}
	}
	return owners
}

func alertMessages(providers []store.AlertProvider, threshold int, inFlight int64, dropped uint64) map[string]string {
	messages := make(map[string]string)
	for _, p := range providers {
		add := func(category, text string) {
			if len(messages[category]) < 3000 {
				messages[category] += "\n" + strings.Join(strings.Fields(p.Name), " ") + ": " + text
			}
		}
		if !p.Gateway && (p.Available == 0 || p.Requests >= 5 && p.Failures == p.Requests) {
			add("outage", "провайдер недоступен: нет доступных ключей или все запросы завершились ошибкой")
		}
		if p.Capacity > 0 && float64(p.Remaining)/float64(p.Capacity) <= float64(threshold)/100 {
			add("capacity", fmt.Sprintf("остаток известной суточной ёмкости %d из %d токенов", p.Remaining, p.Capacity))
		}
		if p.Invalid > 0 {
			add("invalid", fmt.Sprintf("недействительных ключей: %d", p.Invalid))
		}
		if p.Failures >= 5 && p.Failures*5 >= p.Requests {
			add("errors", fmt.Sprintf("ошибки 5xx: %d из %d за 5 мин", p.Failures, p.Requests))
		}
		if p.Limited >= 5 {
			add("limited", fmt.Sprintf("запросов с ответом 429 от провайдера за 5 мин: %d", p.Limited))
		}
		if p.Requests >= 100 && p.Requests*6 >= p.Prior*4 {
			add("usage", fmt.Sprintf("всплеск нагрузки: %d запросов за 5 мин, за предыдущие 30 мин: %d", p.Requests, p.Prior))
		}
		if p.Suspicious >= 20 {
			add("suspicious", fmt.Sprintf("подозрительная активность: %d отказов шлюза для одного ключа за 5 мин", p.Suspicious))
		}
	}
	if inFlight >= 100 || dropped > 0 {
		messages["overload"] = fmt.Sprintf("\nПерегрузка шлюза: одновременных запросов %d, потеряно записей аудита %d", inFlight, dropped)
	}
	return messages
}

func digestDue(s store.AlertSettings, now time.Time) bool {
	return s.Enabled && s.Digest && now.UTC().Format("15:04") >= s.DigestUTC
}

// RunAlerts is started once with the deployment's Telegram owner allowlist.
func (h *Handler) RunAlerts(ctx context.Context, botToken string, ownerIDs []int64) {
	a := &h.alerts
	a.mu.Lock()
	a.token, a.owners = strings.TrimSpace(botToken), alertOwners(ownerIDs)
	ready := a.ready()
	a.mu.Unlock()
	if !ready {
		return
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	var nextDBAlert time.Time
	var dropped uint64
	for ctx.Err() == nil {
		if err := h.pollAlerts(ctx, &dropped); err != nil && ctx.Err() == nil && time.Now().After(nextDBAlert) {
			// With PostgreSQL unavailable only the last confirmed local opt-in is usable.
			a.mu.Lock()
			enabled := a.enabled
			a.mu.Unlock()
			if enabled {
				nextDBAlert = time.Now().Add(time.Hour)
				for _, id := range a.owners {
					if !sendAlert(ctx, a.token, id, "Randamu: ошибка или тайм-аут запроса к PostgreSQL. Проверьте базу данных.") {
						h.log.Warn("database alert delivery failed")
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (h *Handler) pollAlerts(ctx context.Context, dropped *uint64) error {
	a := &h.alerts
	query, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	a.mu.Lock()
	s, err := h.store.AlertSettings(query)
	if err == nil {
		a.enabled = s.Enabled
	}
	a.mu.Unlock()
	current := audit.Dropped()
	lost := current - *dropped
	*dropped = current
	if err != nil || !s.Enabled {
		return err
	}
	providers, err := h.store.AlertProviders(query)
	if err != nil {
		return err
	}
	messages := alertMessages(providers, s.Threshold, proxy.InFlight(), lost)
	now := time.Now().UTC()
	if digestDue(s, now) {
		messages["digest"] = ""
	}
	for category, text := range messages {
		for _, id := range a.owners {
			lease, release := context.WithTimeout(ctx, 5*time.Second)
			claimed, err := h.store.ClaimAlert(lease, id, category)
			release()
			if err != nil {
				return err
			}
			if !claimed {
				continue
			}
			until := now.Add(time.Hour)
			if category == "digest" {
				until = now.Truncate(24 * time.Hour).Add(24 * time.Hour)
				if text == "" {
					db, done := context.WithTimeout(ctx, 15*time.Second)
					d, err := h.store.AlertDigest(db)
					done()
					if err != nil {
						return err
					}
					text = fmt.Sprintf("\nСводка за 24 часа\nЗапросов: %d\nКлиентских ключей: %d\nТокенов: %d\nОшибок 5xx: %d\nЗапросов с 429: %d", d.Requests, d.Clients, d.Tokens, d.Errors, d.Limited)
				}
			}
			if !sendAlert(ctx, a.token, id, "Randamu"+text) {
				h.log.Warn("telegram delivery failed", "category", category)
				continue
			}
			db, done := context.WithTimeout(ctx, 5*time.Second)
			err = h.store.CompleteAlert(db, id, category, until)
			done()
			if err != nil {
				return err
			}
		}
	}
	return nil
}
