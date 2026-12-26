package store

import (
	"context"
	"time"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

const providerColumns = `id, name, kind, base_url, path_prefix, description, enabled,
	default_daily_tokens, created_at, updated_at`

func scanProvider(row interface{ Scan(...any) error }) (domain.Provider, error) {
	var p domain.Provider
	err := row.Scan(&p.ID, &p.Name, &p.Kind, &p.BaseURL, &p.PathPrefix,
		&p.Description, &p.Enabled, &p.DefaultDailyTokens, &p.CreatedAt, &p.UpdatedAt)
	return p, mapError(err)
}

// CreateProvider registers a new upstream provider.
func (s *Store) CreateProvider(ctx context.Context, name string, kind domain.ProviderKind,
	baseURL, pathPrefix, description string, defaultDailyTokens int64) (domain.Provider, error) {

	p := domain.Provider{
		ID:                 uuid.New(),
		Name:               name,
		Kind:               kind,
		BaseURL:            baseURL,
		PathPrefix:         pathPrefix,
		Description:        description,
		Enabled:            true,
		DefaultDailyTokens: defaultDailyTokens,
	}
	err := s.pool.QueryRow(ctx,
		`INSERT INTO providers (id, name, kind, base_url, path_prefix, description, default_daily_tokens)
		 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING `+providerColumns,
		p.ID, p.Name, p.Kind, p.BaseURL, p.PathPrefix, p.Description, p.DefaultDailyTokens,
	).Scan(&p.ID, &p.Name, &p.Kind, &p.BaseURL, &p.PathPrefix,
		&p.Description, &p.Enabled, &p.DefaultDailyTokens, &p.CreatedAt, &p.UpdatedAt)
	return p, mapError(err)
}

// ListProviders returns every configured provider ordered by name.
func (s *Store) ListProviders(ctx context.Context) ([]domain.Provider, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+providerColumns+` FROM providers ORDER BY name`)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	providers := make([]domain.Provider, 0)
	for rows.Next() {
		p, err := scanProvider(rows)
		if err != nil {
			return nil, err
		}
		providers = append(providers, p)
	}
	return providers, mapError(rows.Err())
}

// GetProvider returns one provider by id.
func (s *Store) GetProvider(ctx context.Context, id uuid.UUID) (domain.Provider, error) {
	return scanProvider(s.pool.QueryRow(ctx,
		`SELECT `+providerColumns+` FROM providers WHERE id = $1`, id))
}

// UpdateProvider changes the mutable fields of a provider. Nil arguments keep
// the current value.
func (s *Store) UpdateProvider(ctx context.Context, id uuid.UUID,
	baseURL, pathPrefix, description *string, enabled *bool, defaultDailyTokens *int64) (domain.Provider, error) {

	return scanProvider(s.pool.QueryRow(ctx,
		`UPDATE providers SET
		   base_url             = COALESCE($2, base_url),
		   path_prefix          = COALESCE($3, path_prefix),
		   description          = COALESCE($4, description),
		   enabled              = COALESCE($5, enabled),
		   default_daily_tokens = COALESCE($6, default_daily_tokens),
		   updated_at           = now()
		 WHERE id = $1 RETURNING `+providerColumns,
		id, baseURL, pathPrefix, description, enabled, defaultDailyTokens))
}

// DeleteProvider removes a provider together with its keys.
func (s *Store) DeleteProvider(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM providers WHERE id = $1`, id)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

const upstreamKeyColumns = `id, provider_id, owner_user_id, label, key_fingerprint, status,
	cooldown_until, last_used_at, last_error, consecutive_failures, total_requests, daily_tokens, created_at`

func scanUpstreamKey(row interface{ Scan(...any) error }) (domain.UpstreamKey, error) {
	var k domain.UpstreamKey
	err := row.Scan(&k.ID, &k.ProviderID, &k.OwnerUserID, &k.Label, &k.Fingerprint, &k.Status,
		&k.CooldownUntil, &k.LastUsedAt, &k.LastError, &k.ConsecutiveFailures,
		&k.TotalRequests, &k.DailyTokens, &k.CreatedAt)
	return k, mapError(err)
}

// CreateUpstreamKey stores an encrypted upstream key. The caller is responsible
// for encrypting it; only the fingerprint is searchable.
func (s *Store) CreateUpstreamKey(ctx context.Context, providerID uuid.UUID, owner *uuid.UUID,
	label string, ciphertext []byte, fingerprint string, dailyTokens int64, email string) (domain.UpstreamKey, error) {

	k := domain.UpstreamKey{ID: uuid.New(), ProviderID: providerID, OwnerUserID: owner,
		Label: label, Fingerprint: fingerprint, DailyTokens: dailyTokens}
	err := s.pool.QueryRow(ctx,
		`WITH added AS (
		   INSERT INTO upstream_keys (id, provider_id, owner_user_id, label, key_ciphertext, key_fingerprint, daily_tokens, contributor_email)
		   VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, '')) RETURNING `+upstreamKeyColumns+`
		 ), credited AS (
		   INSERT INTO character_credits (user_id, token)
		   SELECT owner_user_id, character_credit(owner_user_id, key_fingerprint)
		   FROM added WHERE owner_user_id IS NOT NULL
		   ON CONFLICT DO NOTHING
		 )
		 SELECT `+upstreamKeyColumns+` FROM added`,
		k.ID, k.ProviderID, k.OwnerUserID, k.Label, ciphertext, k.Fingerprint, k.DailyTokens, email,
	).Scan(&k.ID, &k.ProviderID, &k.OwnerUserID, &k.Label, &k.Fingerprint, &k.Status,
		&k.CooldownUntil, &k.LastUsedAt, &k.LastError, &k.ConsecutiveFailures,
		&k.TotalRequests, &k.DailyTokens, &k.CreatedAt)
	return k, mapError(err)
}

// ListUpstreamKeys returns every pooled key, newest first. providerID nil
// lists all providers.
func (s *Store) ListUpstreamKeys(ctx context.Context, providerID *uuid.UUID) ([]domain.UpstreamKey, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+upstreamKeyColumns+` FROM upstream_keys
		 WHERE $1::uuid IS NULL OR provider_id = $1
		 ORDER BY created_at DESC`, providerID)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	keys := make([]domain.UpstreamKey, 0)
	for rows.Next() {
		k, err := scanUpstreamKey(rows)
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, mapError(rows.Err())
}

// ListUpstreamKeyExport returns pooled keys with encrypted secrets and provider
// metadata for the administrator export endpoint. providerID nil lists all.
func (s *Store) ListUpstreamKeyExport(ctx context.Context, providerID *uuid.UUID) ([]domain.UpstreamKeyExport, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT k.id, k.provider_id, k.owner_user_id, k.label, k.key_fingerprint, k.status,
		        k.cooldown_until, k.last_used_at, k.last_error, k.consecutive_failures,
		        k.total_requests, k.daily_tokens, k.created_at, p.name, p.kind, k.key_ciphertext
		   FROM upstream_keys k JOIN providers p ON p.id = k.provider_id
		  WHERE $1::uuid IS NULL OR k.provider_id = $1
		  ORDER BY k.created_at DESC`, providerID)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	keys := make([]domain.UpstreamKeyExport, 0)
	for rows.Next() {
		var k domain.UpstreamKeyExport
		if err := rows.Scan(&k.ID, &k.ProviderID, &k.OwnerUserID, &k.Label, &k.Fingerprint,
			&k.Status, &k.CooldownUntil, &k.LastUsedAt, &k.LastError, &k.ConsecutiveFailures,
			&k.TotalRequests, &k.DailyTokens, &k.CreatedAt, &k.ProviderName, &k.ProviderKind, &k.Ciphertext); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, mapError(rows.Err())
}

// ListUserUpstreamKeys returns the keys contributed by one user.
func (s *Store) ListUserUpstreamKeys(ctx context.Context, userID uuid.UUID) ([]domain.UserUpstreamKey, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+upstreamKeyColumns+`, COALESCE(contributor_email, '') FROM upstream_keys
		 WHERE owner_user_id = $1 ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	keys := make([]domain.UserUpstreamKey, 0)
	for rows.Next() {
		var k domain.UserUpstreamKey
		if err := rows.Scan(&k.ID, &k.ProviderID, &k.OwnerUserID, &k.Label, &k.Fingerprint,
			&k.Status, &k.CooldownUntil, &k.LastUsedAt, &k.LastError, &k.ConsecutiveFailures,
			&k.TotalRequests, &k.DailyTokens, &k.CreatedAt, &k.Email); err != nil {
			return nil, mapError(err)
		}
		keys = append(keys, k)
	}
	return keys, mapError(rows.Err())
}

// GetUserUpstreamKey returns one contributed key owned by the user.
func (s *Store) GetUserUpstreamKey(ctx context.Context, userID, id uuid.UUID) (domain.UpstreamKey, error) {
	return scanUpstreamKey(s.pool.QueryRow(ctx,
		`SELECT `+upstreamKeyColumns+` FROM upstream_keys WHERE id = $1 AND owner_user_id = $2`, id, userID))
}

// DeleteUserUpstreamKey removes a contributed key owned by the user.
func (s *Store) DeleteUserUpstreamKey(ctx context.Context, userID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx,
		`DELETE FROM upstream_keys WHERE id = $1 AND owner_user_id = $2`, id, userID)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SetUpstreamKeyStatus changes the administrative status of a pooled key and
// clears its cooldown when it becomes active again.
func (s *Store) SetUpstreamKeyStatus(ctx context.Context, id uuid.UUID, status domain.UpstreamKeyStatus) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE upstream_keys
		 SET status = $2, cooldown_until = NULL, consecutive_failures = 0, updated_at = now()
		 WHERE id = $1`, id, status)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteUpstreamKey removes a key from the pool.
func (s *Store) DeleteUpstreamKey(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM upstream_keys WHERE id = $1`, id)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ClaimKey atomically picks the least recently used healthy key of a provider
// and marks it as used. Already tried keys can be excluded. It returns
// ErrNotFound when no key is available.
func (s *Store) ClaimKey(ctx context.Context, providerID uuid.UUID, exclude []uuid.UUID) (domain.ClaimedKey, error) {
	excluded := make([]string, len(exclude))
	for i, id := range exclude {
		excluded[i] = id.String()
	}

	var claimed domain.ClaimedKey
	err := s.pool.QueryRow(ctx,
		`UPDATE upstream_keys
		 SET last_used_at = now(), total_requests = total_requests + 1, updated_at = now()
		 WHERE id = (
			SELECT id FROM upstream_keys
			WHERE provider_id = $1
			  AND status = 'active'
			  AND (cooldown_until IS NULL OR cooldown_until <= now())
			  AND id NOT IN (SELECT u::uuid FROM unnest($2::text[]) AS u)
			ORDER BY last_used_at ASC NULLS FIRST, consecutive_failures ASC, id
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		 )
		 RETURNING id, provider_id, key_ciphertext`, providerID, excluded,
	).Scan(&claimed.ID, &claimed.ProviderID, &claimed.Ciphertext)
	return claimed, mapError(err)
}

// ClaimKeyByID claims one specific healthy key. It is used for Files API
// stickiness so that a file is always handled by the key that created it.
func (s *Store) ClaimKeyByID(ctx context.Context, id uuid.UUID) (domain.ClaimedKey, error) {
	var claimed domain.ClaimedKey
	err := s.pool.QueryRow(ctx,
		`UPDATE upstream_keys
		 SET last_used_at = now(), total_requests = total_requests + 1, updated_at = now()
		 WHERE id = $1 AND status = 'active'
		   AND (cooldown_until IS NULL OR cooldown_until <= now())
		 RETURNING id, provider_id, key_ciphertext`, id,
	).Scan(&claimed.ID, &claimed.ProviderID, &claimed.Ciphertext)
	return claimed, mapError(err)
}

// MarkKeySuccess clears failures and cooldown after a good request.
func (s *Store) MarkKeySuccess(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE upstream_keys
		 SET consecutive_failures = 0, cooldown_until = NULL, last_error = '', updated_at = now()
		 WHERE id = $1`, id)
	return mapError(err)
}

// MarkKeyFailure puts a key in cooldown after a retryable failure.
func (s *Store) MarkKeyFailure(ctx context.Context, id uuid.UUID, cooldownUntil time.Time, message string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE upstream_keys
		 SET consecutive_failures = consecutive_failures + 1,
		     cooldown_until = $2, last_error = $3, updated_at = now()
		 WHERE id = $1`, id, cooldownUntil, message)
	return mapError(err)
}

// MarkKeyInvalid disables a key that upstream rejected as invalid.
func (s *Store) MarkKeyInvalid(ctx context.Context, id uuid.UUID, message string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE upstream_keys
		 SET status = 'invalid', cooldown_until = NULL, last_error = $2, updated_at = now()
		 WHERE id = $1`, id, message)
	return mapError(err)
}

// UpstreamKeyTokensToday returns the tokens served by one upstream key since
// the current UTC day started.
func (s *Store) UpstreamKeyTokensToday(ctx context.Context, keyID uuid.UUID) (int64, error) {
	var tokens int64
	err := s.pool.QueryRow(ctx,
		`SELECT coalesce(sum(total_tokens), 0) FROM request_log
		 WHERE upstream_key_id = $1
		   AND created_at >= date_trunc('day', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'`,
		keyID).Scan(&tokens)
	return tokens, mapError(err)
}

// RecordQuotaHit notes that an upstream key hit its quota (429): the tokens it
// served today become its observed daily capacity.
func (s *Store) RecordQuotaHit(ctx context.Context, keyID uuid.UUID) error {
	tokens, err := s.UpstreamKeyTokensToday(ctx, keyID)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx,
		`INSERT INTO upstream_key_daily (key_id, day, tokens, quota_hits, capacity)
		 VALUES ($1, (now() AT TIME ZONE 'UTC')::date, $2, 1, $2)
		 ON CONFLICT (key_id, day) DO UPDATE
		 SET tokens = EXCLUDED.tokens,
		     quota_hits = upstream_key_daily.quota_hits + 1,
		     capacity = GREATEST(upstream_key_daily.capacity, EXCLUDED.capacity)`,
		keyID, tokens)
	return mapError(err)
}

// UpstreamKeyCapacityToday returns the observed capacity of a key today (0 if
// no quota hit has been observed yet).
func (s *Store) UpstreamKeyCapacityToday(ctx context.Context, keyID uuid.UUID) (int64, error) {
	var capacity int64
	err := s.pool.QueryRow(ctx,
		`SELECT capacity FROM upstream_key_daily
		 WHERE key_id = $1 AND day = (now() AT TIME ZONE 'UTC')::date`, keyID).Scan(&capacity)
	if err != nil {
		if mapError(err) == ErrNotFound {
			return 0, nil
		}
		return 0, mapError(err)
	}
	return capacity, nil
}

// UserEntitlement computes a user's inference share for the current UTC day.
// Regular users get 70% of the capacity of their active contributed keys; the
// rest goes to the shared pool. Premium users and admins are unlimited.
func (s *Store) UserEntitlement(ctx context.Context, userID uuid.UUID) (domain.Entitlement, error) {
	var rank string
	if err := s.pool.QueryRow(ctx, `SELECT `+effectiveRank+` FROM users WHERE id = $1 AND NOT suspended`, userID).Scan(&rank); err != nil {
		return domain.Entitlement{}, mapError(err)
	}
	e := domain.Entitlement{Rank: rank}
	if rank == domain.RankPremium || rank == domain.RankAdmin {
		e.Unlimited = true
		return e, nil
	}

	rows, err := s.pool.Query(ctx,
		`SELECT k.id,
		        COALESCE(d.capacity, 0),
		        k.daily_tokens,
		        p.default_daily_tokens
		 FROM upstream_keys k
		 JOIN providers p ON p.id = k.provider_id
		 LEFT JOIN upstream_key_daily d
		   ON d.key_id = k.id AND d.day = (now() AT TIME ZONE 'UTC')::date
		 WHERE k.owner_user_id = $1 AND k.status = 'active'`, userID)
	if err != nil {
		return e, mapError(err)
	}
	defer rows.Close()

	unlimited := false
	for rows.Next() {
		var keyID uuid.UUID
		var observed, keyCap, providerCap int64
		if err := rows.Scan(&keyID, &observed, &keyCap, &providerCap); err != nil {
			return e, mapError(err)
		}
		e.ContributedKeys++
		capacity := observed
		if capacity == 0 {
			capacity = keyCap
		}
		if capacity == 0 {
			capacity = providerCap
		}
		if capacity == 0 {
			unlimited = true
			continue
		}
		e.CapacityToday += capacity
	}
	if err := rows.Err(); err != nil {
		return e, mapError(err)
	}
	if unlimited {
		e.Unlimited = true
		return e, nil
	}
	e.EntitlementToday = e.CapacityToday * 70 / 100

	if err := s.pool.QueryRow(ctx,
		`SELECT coalesce(sum(l.total_tokens), 0)
		 FROM request_log l
		 JOIN client_keys c ON c.id = l.client_key_id
		 WHERE c.user_id = $1
		   AND l.created_at >= date_trunc('day', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'`,
		userID).Scan(&e.UsedToday); err != nil {
		return e, mapError(err)
	}
	if e.UsedToday < e.EntitlementToday {
		e.RemainingToday = e.EntitlementToday - e.UsedToday
	}
	return e, nil
}
