package store

import (
	"context"
	"time"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

type PoolEntry struct {
	domain.UpstreamKey
	LastCheckedAt *time.Time `json:"last_checked_at,omitempty"`
	CheckResult   string     `json:"check_result"`
	TokensToday   int64      `json:"tokens_today"`
	Capacity      int64      `json:"capacity"`
	Remaining     *int64     `json:"remaining"`
}

func (s *Store) PoolOverview(ctx context.Context) ([]PoolEntry, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT k.id, k.provider_id, k.owner_user_id, k.label, k.key_fingerprint, k.status,
		       k.cooldown_until, k.last_used_at, k.consecutive_failures, k.total_requests,
		       k.daily_tokens, k.created_at, k.last_checked_at, k.check_result,
		       coalesce(l.tokens, 0), coalesce(nullif(d.capacity, 0), nullif(k.daily_tokens, 0), p.default_daily_tokens)
		FROM upstream_keys k JOIN providers p ON p.id = k.provider_id
		LEFT JOIN upstream_key_daily d ON d.key_id = k.id AND d.day = (now() AT TIME ZONE 'UTC')::date
		LEFT JOIN (
			SELECT upstream_key_id, sum(total_tokens) tokens FROM request_log
			WHERE created_at >= date_trunc('day', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'
			GROUP BY upstream_key_id
		) l ON l.upstream_key_id = k.id
		ORDER BY k.created_at DESC, k.id`)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	entries := make([]PoolEntry, 0)
	for rows.Next() {
		var k PoolEntry
		if err := rows.Scan(&k.ID, &k.ProviderID, &k.OwnerUserID, &k.Label, &k.Fingerprint, &k.Status,
			&k.CooldownUntil, &k.LastUsedAt, &k.ConsecutiveFailures, &k.TotalRequests,
			&k.DailyTokens, &k.CreatedAt, &k.LastCheckedAt, &k.CheckResult, &k.TokensToday, &k.Capacity); err != nil {
			return nil, mapError(err)
		}
		if k.Capacity > 0 {
			remaining := max(0, k.Capacity-k.TokensToday)
			k.Remaining = &remaining
		}
		entries = append(entries, k)
	}
	return entries, mapError(rows.Err())
}

// UpdatePool applies one operation atomically, including when a selected key disappeared.
func (s *Store) UpdatePool(ctx context.Context, ids []uuid.UUID, status *string, limit *int64) error {
	tag, err := s.pool.Exec(ctx, `
		WITH selected AS MATERIALIZED (
			SELECT id FROM upstream_keys WHERE id = ANY($1::uuid[]) ORDER BY id FOR UPDATE
		)
		UPDATE upstream_keys SET status = coalesce($2, status), daily_tokens = coalesce($3, daily_tokens),
		       cooldown_until = CASE WHEN $2::text IS NULL THEN cooldown_until END,
		       consecutive_failures = CASE WHEN $2 IS NULL THEN consecutive_failures ELSE 0 END,
		       last_error = CASE WHEN $2 IS NULL THEN last_error ELSE '' END, updated_at = now()
		WHERE id IN (SELECT id FROM selected) AND (SELECT count(*) FROM selected) = cardinality($1)`, ids, status, limit)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != int64(len(ids)) {
		return ErrNotFound
	}
	return nil
}

type PoolProbe struct {
	ID         uuid.UUID
	Provider   domain.Provider
	Ciphertext []byte `json:"-"`
}

func (s *Store) PoolProbes(ctx context.Context, ids []uuid.UUID) ([]PoolProbe, error) {
	rows, err := s.pool.Query(ctx, `SELECT k.id, p.kind, p.enabled, p.base_url, p.path_prefix, k.key_ciphertext
		FROM upstream_keys k JOIN providers p ON p.id = k.provider_id WHERE k.id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	probes := make([]PoolProbe, 0, len(ids))
	for rows.Next() {
		var k PoolProbe
		p := &k.Provider
		if err := rows.Scan(&k.ID, &p.Kind, &p.Enabled, &p.BaseURL, &p.PathPrefix, &k.Ciphertext); err != nil {
			return nil, mapError(err)
		}
		probes = append(probes, k)
	}
	if err := rows.Err(); err != nil {
		return nil, mapError(err)
	}
	if len(probes) != len(ids) {
		return nil, ErrNotFound
	}
	return probes, nil
}

// SavePoolCheck never changes routing state: a models endpoint may have different permissions from inference.
func (s *Store) SavePoolCheck(ctx context.Context, id uuid.UUID, result string) error {
	_, err := s.pool.Exec(ctx, `UPDATE upstream_keys SET last_checked_at = now(), check_result = $2 WHERE id = $1`, id, result)
	return mapError(err)
}
