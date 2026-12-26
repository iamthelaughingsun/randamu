// Package domain contains the shared data types of the randamu gateway.
// Every other package may depend on it, so it must stay dependency-free.
package domain

import (
	"time"

	"github.com/google/uuid"
)

// User ranks: regular contributors get 70% of their keys' capacity, premium
// users and admins get unlimited inference.
const (
	RankUser    = "user"
	RankPremium = "premium"
	RankAdmin   = "admin"
)

// User is an account that owns client API keys and may have contributed
// upstream API keys to the shared pool.
type User struct {
	ID         uuid.UUID `json:"id"`
	Email      string    `json:"email"`
	Name       string    `json:"name"`
	Rank       string    `json:"rank"`
	CreatedAt  time.Time `json:"created_at"`
	TelegramID *int64    `json:"telegram_id,omitempty"`
	Service    bool      `json:"service,omitempty"`
}

// Character contains only editable appearance options. Zero is a valid
// palette selection, so missing options are distinct from the first color.
type Character struct {
	Name      string `json:"name"`
	Class     string `json:"class"`
	Skin      *uint8 `json:"skin"`
	Hair      *uint8 `json:"hair"`
	HairColor *uint8 `json:"hair_color"`
	Outfit    *uint8 `json:"outfit"`
	Eyes      *uint8 `json:"eyes"`
}

type CharacterProfile struct {
	Character *Character `json:"character"`
	HeroLevel int        `json:"hero_level"`
}

// ClientKeyLimits are the per-key quotas. Zero means "no limit"; RPM = 0
// falls back to the global rate limit setting.
type ClientKeyLimits struct {
	RPM           int   `json:"rpm"`
	RPD           int   `json:"rpd"`
	DailyTokens   int64 `json:"daily_tokens"`
	MonthlyTokens int64 `json:"monthly_tokens"`
}

// ClientKey is an API key issued by randamu to a user. Only its hash is
// stored; the plaintext value is shown exactly once at creation time.
type ClientKey struct {
	ID        uuid.UUID  `json:"id"`
	UserID    uuid.UUID  `json:"user_id"`
	Name      string     `json:"name"`
	Prefix    string     `json:"prefix"`
	CreatedAt time.Time  `json:"created_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	ClientKeyLimits
}

// ClientKeyUsage is the quota consumption of one client key: requests and
// tokens since the current UTC day and month started.
type ClientKeyUsage struct {
	ClientKeyLimits
	RequestsToday   int64 `json:"requests_today"`
	TokensToday     int64 `json:"tokens_today"`
	TokensThisMonth int64 `json:"tokens_this_month"`
}

// QuotaDecision is the result of the per-request quota check: either a
// rejection reason, or the limits to apply (Unlimited skips all limits).
type QuotaDecision struct {
	Limits    ClientKeyLimits
	Unlimited bool
	Reason    string
}

// Entitlement is a user's inference share for the current UTC day.
type Entitlement struct {
	Rank             string `json:"rank"`
	ContributedKeys  int    `json:"contributed_keys"`
	CapacityToday    int64  `json:"capacity_today"`
	EntitlementToday int64  `json:"entitlement_today"`
	UsedToday        int64  `json:"used_today"`
	RemainingToday   int64  `json:"remaining_today"`
	Unlimited        bool   `json:"unlimited"`
}

// ClientIdentity is the authenticated caller behind a proxied request.
type ClientIdentity struct {
	KeyID  uuid.UUID
	UserID uuid.UUID
}

// ProviderKind is the wire protocol of an upstream provider.
type ProviderKind string

const (
	// ProviderGemini is the native Gemini API (x-goog-api-key).
	ProviderGemini ProviderKind = "gemini"
	// ProviderOpenAI is any OpenAI-compatible API (Authorization: Bearer):
	// Groq, OpenRouter, Cloudflare Workers AI, vLLM, ...
	ProviderOpenAI ProviderKind = "openai"
)

// Provider is one upstream service randamu can route requests to. Keys in
// the pool always belong to exactly one provider.
type Provider struct {
	ID          uuid.UUID    `json:"id"`
	Name        string       `json:"name"`
	Kind        ProviderKind `json:"kind"`
	BaseURL     string       `json:"base_url"`
	PathPrefix  string       `json:"path_prefix"`
	Description string       `json:"description"`
	Enabled     bool         `json:"enabled"`
	// DefaultDailyTokens is the expected tokens/day one key of this provider
	// can serve; 0 means unlimited/unknown.
	DefaultDailyTokens int64     `json:"default_daily_tokens"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// UpstreamKeyStatus describes the health of a pooled upstream key.
type UpstreamKeyStatus string

const (
	UpstreamKeyActive   UpstreamKeyStatus = "active"
	UpstreamKeyDisabled UpstreamKeyStatus = "disabled"
	UpstreamKeyInvalid  UpstreamKeyStatus = "invalid"
)

// UpstreamKey is a masked view of a pooled upstream key. The plaintext key is
// never returned by any API; it is stored encrypted at rest.
type UpstreamKey struct {
	ID                  uuid.UUID         `json:"id"`
	ProviderID          uuid.UUID         `json:"provider_id"`
	OwnerUserID         *uuid.UUID        `json:"owner_user_id,omitempty"`
	Label               string            `json:"label"`
	Fingerprint         string            `json:"fingerprint"`
	Status              UpstreamKeyStatus `json:"status"`
	CooldownUntil       *time.Time        `json:"cooldown_until,omitempty"`
	LastUsedAt          *time.Time        `json:"last_used_at,omitempty"`
	LastError           string            `json:"last_error,omitempty"`
	ConsecutiveFailures int               `json:"consecutive_failures"`
	TotalRequests       int64             `json:"total_requests"`
	// DailyTokens is the per-key override of the provider capacity; 0 means
	// the provider default applies.
	DailyTokens int64     `json:"daily_tokens"`
	CreatedAt   time.Time `json:"created_at"`
}

// UserUpstreamKey keeps private provider account details out of shared pool views.
type UserUpstreamKey struct {
	UpstreamKey
	Email string `json:"email,omitempty"`
}

// UpstreamKeyExport is a pooled key together with its encrypted secret and
// provider metadata. It is used only by the administrator export endpoint.
type UpstreamKeyExport struct {
	UpstreamKey
	ProviderName string
	ProviderKind ProviderKind
	Ciphertext   []byte
}

// Key is a decrypted upstream key ready to be used for a request.
type Key struct {
	ID         uuid.UUID
	ProviderID uuid.UUID
	APIKey     string
}

// Route is a provider together with a key claimed from its pool: everything
// the proxy needs to send one attempt upstream.
type Route struct {
	Key      Key
	Provider Provider
}

// ClaimedKey is what the store atomically hands out when a request picks an
// upstream key. Ciphertext is decrypted by the pool before use.
type ClaimedKey struct {
	ID         uuid.UUID
	ProviderID uuid.UUID
	Ciphertext []byte
}

// AuditEntry is one proxied request, persisted asynchronously.
type AuditEntry struct {
	Channel        string
	TTFTMS         *int
	TPS            *float64
	AttemptsDetail []Attempt
	RequestID      string
	ClientKeyID    *uuid.UUID
	UpstreamKeyID  *uuid.UUID
	ProviderID     *uuid.UUID
	Method         string
	Path           string
	Model          string
	StatusCode     int
	UpstreamStatus int
	Attempts       int
	LatencyMS      int
	PromptTokens   *int64
	TotalTokens    *int64
	Error          string
	CreatedAt      time.Time
}

// ResourceRoute remembers which upstream key created a provider resource
// (files, cachedContents, batches, tunedModels), so subsequent operations on
// that resource hit the same upstream project.
type ResourceRoute struct {
	ResourceName  string    `json:"resource_name"`
	UpstreamKeyID uuid.UUID `json:"upstream_key_id"`
	CreatedAt     time.Time `json:"created_at"`
}

// RequestLogEntry is one recorded proxied request returned by the admin API.
type RequestLogEntry struct {
	Channel        string     `json:"channel"`
	TTFTMS         *int       `json:"ttft_ms,omitempty"`
	TPS            *float64   `json:"tps,omitempty"`
	AttemptsDetail []Attempt  `json:"attempts_detail,omitempty"`
	UserID         *uuid.UUID `json:"user_id,omitempty"`
	Provider       string     `json:"provider"`
	Rank           string     `json:"rank"`
	ID             int64      `json:"id"`
	RequestID      string     `json:"request_id"`
	ClientKeyID    *uuid.UUID `json:"client_key_id,omitempty"`
	UpstreamKeyID  *uuid.UUID `json:"upstream_key_id,omitempty"`
	ProviderID     *uuid.UUID `json:"provider_id,omitempty"`
	Method         string     `json:"method"`
	Path           string     `json:"path"`
	Model          string     `json:"model"`
	StatusCode     int        `json:"status_code"`
	UpstreamStatus int        `json:"upstream_status"`
	Attempts       int        `json:"attempts"`
	LatencyMS      int        `json:"latency_ms"`
	PromptTokens   *int64     `json:"prompt_tokens,omitempty"`
	TotalTokens    *int64     `json:"total_tokens,omitempty"`
	Error          string     `json:"error,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

// Attempt records time to upstream headers or transport failure (status 0).
type Attempt struct {
	KeyID     uuid.UUID `json:"key_id"`
	Status    int       `json:"status"`
	LatencyMS int       `json:"latency_ms"`
}

// PoolStats is the aggregate health of the upstream key pool.
type PoolStats struct {
	Active   int64 `json:"active"`
	Disabled int64 `json:"disabled"`
	Invalid  int64 `json:"invalid"`
}

// Stats is the payload of the admin statistics endpoint.
type Stats struct {
	Users           int64     `json:"users"`
	ClientKeys      int64     `json:"client_keys"`
	Providers       int64     `json:"providers"`
	Pool            PoolStats `json:"pool"`
	RequestsLast24h int64     `json:"requests_last_24h"`
	ErrorsLast24h   int64     `json:"errors_last_24h"`
}
