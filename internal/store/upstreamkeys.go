package store

import (
	"context"
	"time"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

const providerColumns = `id, name, kind, base_url, path_prefix, description, enabled, created_at, updated_at`

func scanProvider(row interface{ Scan(...any) error }) (domain.Provider, error) {
	var p domain.Provider
	err := row.Scan(&p.ID, &p.Name, &p.Kind, &p.BaseURL, &p.PathPrefix,
		&p.Description, &p.Enabled, &p.CreatedAt, &p.UpdatedAt)
	return p, mapError(err)
}

// CreateProvider registers a new upstream provider.
func (s *Store) CreateProvider(ctx context.Context, name string, kind domain.ProviderKind,
	baseURL, pathPrefix, description string) (domain.Provider, error) {

	p := domain.Provider{
		ID:          uuid.New(),
		Name:        name,
		Kind:        kind,
		BaseURL:     baseURL,
		PathPrefix:  pathPrefix,
		Description: description,
		Enabled:     true,
	}
	err := s.pool.QueryRow(ctx,
		`INSERT INTO providers (id, name, kind, base_url, path_prefix, description)
		 VALUES ($1, $2, $3, $4, $5, $6) RETURNING `+providerColumns,
		p.ID, p.Name, p.Kind, p.BaseURL, p.PathPrefix, p.Description,
	).Scan(&p.ID, &p.Name, &p.Kind, &p.BaseURL, &p.PathPrefix,
		&p.Description, &p.Enabled, &p.CreatedAt, &p.UpdatedAt)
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
	baseURL, pathPrefix, description *string, enabled *bool) (domain.Provider, error) {

	return scanProvider(s.pool.QueryRow(ctx,
		`UPDATE providers SET
		   base_url    = COALESCE($2, base_url),
		   path_prefix = COALESCE($3, path_prefix),
		   description = COALESCE($4, description),
		   enabled     = COALESCE($5, enabled),
		   updated_at  = now()
		 WHERE id = $1 RETURNING `+providerColumns,
		id, baseURL, pathPrefix, description, enabled))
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
	cooldown_until, last_used_at, last_error, consecutive_failures, total_requests, created_at`

func scanUpstreamKey(row interface{ Scan(...any) error }) (domain.UpstreamKey, error) {
	var k domain.UpstreamKey
	err := row.Scan(&k.ID, &k.ProviderID, &k.OwnerUserID, &k.Label, &k.Fingerprint, &k.Status,
		&k.CooldownUntil, &k.LastUsedAt, &k.LastError, &k.ConsecutiveFailures,
		&k.TotalRequests, &k.CreatedAt)
	return k, mapError(err)
}

// CreateUpstreamKey stores an encrypted upstream key. The caller is responsible
// for encrypting it; only the fingerprint is searchable.
func (s *Store) CreateUpstreamKey(ctx context.Context, providerID uuid.UUID, owner *uuid.UUID,
	label string, ciphertext []byte, fingerprint string) (domain.UpstreamKey, error) {

	k := domain.UpstreamKey{ID: uuid.New(), ProviderID: providerID, OwnerUserID: owner,
		Label: label, Fingerprint: fingerprint}
	err := s.pool.QueryRow(ctx,
		`INSERT INTO upstream_keys (id, provider_id, owner_user_id, label, key_ciphertext, key_fingerprint)
		 VALUES ($1, $2, $3, $4, $5, $6) RETURNING `+upstreamKeyColumns,
		k.ID, k.ProviderID, k.OwnerUserID, k.Label, ciphertext, k.Fingerprint,
	).Scan(&k.ID, &k.ProviderID, &k.OwnerUserID, &k.Label, &k.Fingerprint, &k.Status,
		&k.CooldownUntil, &k.LastUsedAt, &k.LastError, &k.ConsecutiveFailures,
		&k.TotalRequests, &k.CreatedAt)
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
