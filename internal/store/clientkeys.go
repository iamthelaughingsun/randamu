package store

import (
	"context"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

const clientKeyColumns = `id, user_id, name, key_prefix, created_at, revoked_at,
	rpm, rpd, daily_tokens, monthly_tokens`

func scanClientKey(row interface{ Scan(...any) error }) (domain.ClientKey, error) {
	var k domain.ClientKey
	err := row.Scan(&k.ID, &k.UserID, &k.Name, &k.Prefix, &k.CreatedAt, &k.RevokedAt,
		&k.RPM, &k.RPD, &k.DailyTokens, &k.MonthlyTokens)
	return k, mapError(err)
}

// CreateClientKey stores a hashed randamu API key with its quota limits.
func (s *Store) CreateClientKey(ctx context.Context, userID uuid.UUID, name string, keyHash []byte,
	prefix string, limits domain.ClientKeyLimits) (domain.ClientKey, error) {

	k := domain.ClientKey{ID: uuid.New(), UserID: userID, Name: name, Prefix: prefix,
		ClientKeyLimits: limits}
	err := s.pool.QueryRow(ctx,
		`INSERT INTO client_keys (id, user_id, name, key_hash, key_prefix, rpm, rpd, daily_tokens, monthly_tokens)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING created_at`,
		k.ID, k.UserID, k.Name, keyHash, k.Prefix,
		k.RPM, k.RPD, k.DailyTokens, k.MonthlyTokens,
	).Scan(&k.CreatedAt)
	return k, mapError(err)
}

// Authenticate resolves a key hash to its non-revoked client key.
func (s *Store) Authenticate(ctx context.Context, keyHash []byte) (domain.ClientIdentity, error) {
	var id domain.ClientIdentity
	err := s.pool.QueryRow(ctx,
		`SELECT id, user_id FROM client_keys WHERE key_hash = $1 AND revoked_at IS NULL`,
		keyHash,
	).Scan(&id.KeyID, &id.UserID)
	return id, mapError(err)
}

// ListClientKeys returns all client keys, newest first.
func (s *Store) ListClientKeys(ctx context.Context) ([]domain.ClientKey, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+clientKeyColumns+` FROM client_keys ORDER BY created_at DESC`)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	keys := make([]domain.ClientKey, 0)
	for rows.Next() {
		k, err := scanClientKey(rows)
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, mapError(rows.Err())
}

// GetClientKey returns one client key with its limits.
func (s *Store) GetClientKey(ctx context.Context, id uuid.UUID) (domain.ClientKey, error) {
	return scanClientKey(s.pool.QueryRow(ctx,
		`SELECT `+clientKeyColumns+` FROM client_keys WHERE id = $1`, id))
}

// UpdateClientKeyLimits replaces the quota limits of a client key.
func (s *Store) UpdateClientKeyLimits(ctx context.Context, id uuid.UUID, limits domain.ClientKeyLimits) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE client_keys SET rpm = $2, rpd = $3, daily_tokens = $4, monthly_tokens = $5
		 WHERE id = $1 AND revoked_at IS NULL`,
		id, limits.RPM, limits.RPD, limits.DailyTokens, limits.MonthlyTokens)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// RevokeClientKey permanently disables a client key.
func (s *Store) RevokeClientKey(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE client_keys SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, id)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ClientKeyUsage returns the limits of a client key together with its usage
// for the current UTC day and month.
func (s *Store) ClientKeyUsage(ctx context.Context, id uuid.UUID) (domain.ClientKeyUsage, error) {
	var u domain.ClientKeyUsage
	err := s.pool.QueryRow(ctx,
		`WITH day_start AS (SELECT date_trunc('day', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' AS ts),
		      month_start AS (SELECT date_trunc('month', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' AS ts)
		 SELECT k.rpm, k.rpd, k.daily_tokens, k.monthly_tokens,
		        count(l.id) FILTER (WHERE l.created_at >= (SELECT ts FROM day_start)),
		        coalesce(sum(l.total_tokens) FILTER (WHERE l.created_at >= (SELECT ts FROM day_start)), 0),
		        coalesce(sum(l.total_tokens), 0)
		 FROM client_keys k
		 LEFT JOIN request_log l ON l.client_key_id = k.id
		   AND l.created_at >= (SELECT ts FROM month_start)
		 WHERE k.id = $1
		 GROUP BY k.id`, id,
	).Scan(&u.RPM, &u.RPD, &u.DailyTokens, &u.MonthlyTokens,
		&u.RequestsToday, &u.TokensToday, &u.TokensThisMonth)
	if err != nil {
		return u, mapError(err)
	}
	return u, nil
}

// CheckQuota returns the limits of a client key and decides whether the
// request is allowed. Premium users and admins are unlimited; regular users
// are limited by their per-key limits and by their daily inference share
// (70% of the capacity of the upstream keys they contributed).
func (s *Store) CheckQuota(ctx context.Context, id uuid.UUID) (domain.QuotaDecision, error) {
	var userID uuid.UUID
	var limits domain.ClientKeyLimits
	err := s.pool.QueryRow(ctx,
		`SELECT c.user_id, c.rpm, c.rpd, c.daily_tokens, c.monthly_tokens
		 FROM client_keys c WHERE c.id = $1`, id,
	).Scan(&userID, &limits.RPM, &limits.RPD, &limits.DailyTokens, &limits.MonthlyTokens)
	if err != nil {
		return domain.QuotaDecision{}, mapError(err)
	}
	decision := domain.QuotaDecision{Limits: limits}

	entitlement, err := s.UserEntitlement(ctx, userID)
	if err != nil {
		return decision, err
	}
	if entitlement.Rank == domain.RankPremium || entitlement.Rank == domain.RankAdmin {
		decision.Unlimited = true
		return decision, nil
	}
	if entitlement.ContributedKeys == 0 {
		decision.Reason = "no contributed keys: add an API key to get inference"
		return decision, nil
	}
	if !entitlement.Unlimited && entitlement.UsedToday >= entitlement.EntitlementToday {
		decision.Reason = "daily inference share exhausted (70% of contributed keys)"
		return decision, nil
	}

	usage, err := s.ClientKeyUsage(ctx, id)
	if err != nil {
		return decision, err
	}
	switch {
	case limits.RPD > 0 && usage.RequestsToday >= int64(limits.RPD):
		decision.Reason = "daily request limit exceeded"
	case limits.DailyTokens > 0 && usage.TokensToday >= limits.DailyTokens:
		decision.Reason = "daily token limit exceeded"
	case limits.MonthlyTokens > 0 && usage.TokensThisMonth >= limits.MonthlyTokens:
		decision.Reason = "monthly token limit exceeded"
	}
	return decision, nil
}
