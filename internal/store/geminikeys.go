package store

import (
	"context"
	"time"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

const geminiKeyColumns = `id, owner_user_id, label, key_fingerprint, status,
	cooldown_until, last_used_at, last_error, consecutive_failures, total_requests, created_at`

func scanGeminiKey(row interface{ Scan(...any) error }) (domain.GeminiKey, error) {
	var k domain.GeminiKey
	err := row.Scan(&k.ID, &k.OwnerUserID, &k.Label, &k.Fingerprint, &k.Status,
		&k.CooldownUntil, &k.LastUsedAt, &k.LastError, &k.ConsecutiveFailures,
		&k.TotalRequests, &k.CreatedAt)
	return k, mapError(err)
}

// CreateGeminiKey stores an encrypted upstream key. The caller is responsible
// for encrypting it; only the fingerprint is searchable.
func (s *Store) CreateGeminiKey(ctx context.Context, owner *uuid.UUID, label string, ciphertext []byte, fingerprint string) (domain.GeminiKey, error) {
	k := domain.GeminiKey{ID: uuid.New(), OwnerUserID: owner, Label: label, Fingerprint: fingerprint}
	err := s.pool.QueryRow(ctx,
		`INSERT INTO gemini_keys (id, owner_user_id, label, key_ciphertext, key_fingerprint)
		 VALUES ($1, $2, $3, $4, $5) RETURNING `+geminiKeyColumns,
		k.ID, k.OwnerUserID, k.Label, ciphertext, k.Fingerprint,
	).Scan(&k.ID, &k.OwnerUserID, &k.Label, &k.Fingerprint, &k.Status, &k.CooldownUntil,
		&k.LastUsedAt, &k.LastError, &k.ConsecutiveFailures, &k.TotalRequests, &k.CreatedAt)
	return k, mapError(err)
}

// ListGeminiKeys returns every pooled key, newest first.
func (s *Store) ListGeminiKeys(ctx context.Context) ([]domain.GeminiKey, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+geminiKeyColumns+` FROM gemini_keys ORDER BY created_at DESC`)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	keys := make([]domain.GeminiKey, 0)
	for rows.Next() {
		k, err := scanGeminiKey(rows)
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, mapError(rows.Err())
}

// SetGeminiKeyStatus changes the administrative status of a pooled key and
// clears its cooldown when it becomes active again.
func (s *Store) SetGeminiKeyStatus(ctx context.Context, id uuid.UUID, status domain.GeminiKeyStatus) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE gemini_keys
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

// DeleteGeminiKey removes a key from the pool.
func (s *Store) DeleteGeminiKey(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM gemini_keys WHERE id = $1`, id)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ClaimGeminiKey atomically picks the least recently used healthy key and
// marks it as used. Already tried keys can be excluded. It returns
// ErrNotFound when no key is available.
func (s *Store) ClaimGeminiKey(ctx context.Context, exclude []uuid.UUID) (domain.ClaimedKey, error) {
	excluded := make([]string, len(exclude))
	for i, id := range exclude {
		excluded[i] = id.String()
	}

	var claimed domain.ClaimedKey
	err := s.pool.QueryRow(ctx,
		`UPDATE gemini_keys
		 SET last_used_at = now(), total_requests = total_requests + 1, updated_at = now()
		 WHERE id = (
			 SELECT id FROM gemini_keys
			 WHERE status = 'active'
			   AND (cooldown_until IS NULL OR cooldown_until <= now())
			   AND id NOT IN (SELECT u::uuid FROM unnest($1::text[]) AS u)
			 ORDER BY last_used_at ASC NULLS FIRST, consecutive_failures ASC, id
			 LIMIT 1
			 FOR UPDATE SKIP LOCKED
		 )
		 RETURNING id, key_ciphertext`, excluded,
	).Scan(&claimed.ID, &claimed.Ciphertext)
	return claimed, mapError(err)
}

// ClaimGeminiKeyByID claims one specific healthy key. It is used for Files API
// stickiness so that a file is always handled by the key that created it.
func (s *Store) ClaimGeminiKeyByID(ctx context.Context, id uuid.UUID) (domain.ClaimedKey, error) {
	var claimed domain.ClaimedKey
	err := s.pool.QueryRow(ctx,
		`UPDATE gemini_keys
		 SET last_used_at = now(), total_requests = total_requests + 1, updated_at = now()
		 WHERE id = $1 AND status = 'active'
		   AND (cooldown_until IS NULL OR cooldown_until <= now())
		 RETURNING id, key_ciphertext`, id,
	).Scan(&claimed.ID, &claimed.Ciphertext)
	return claimed, mapError(err)
}

// MarkGeminiKeySuccess clears failures and cooldown after a good request.
func (s *Store) MarkGeminiKeySuccess(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE gemini_keys
		 SET consecutive_failures = 0, cooldown_until = NULL, last_error = '', updated_at = now()
		 WHERE id = $1`, id)
	return mapError(err)
}

// MarkGeminiKeyFailure puts a key in cooldown after a retryable failure.
func (s *Store) MarkGeminiKeyFailure(ctx context.Context, id uuid.UUID, cooldownUntil time.Time, message string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE gemini_keys
		 SET consecutive_failures = consecutive_failures + 1,
		     cooldown_until = $2, last_error = $3, updated_at = now()
		 WHERE id = $1`, id, cooldownUntil, message)
	return mapError(err)
}

// MarkGeminiKeyInvalid disables a key that upstream rejected as invalid.
func (s *Store) MarkGeminiKeyInvalid(ctx context.Context, id uuid.UUID, message string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE gemini_keys
		 SET status = 'invalid', cooldown_until = NULL, last_error = $2, updated_at = now()
		 WHERE id = $1`, id, message)
	return mapError(err)
}

// GetGeminiKeyStatus returns the current status of one pooled key.
func (s *Store) GetGeminiKeyStatus(ctx context.Context, id uuid.UUID) (domain.GeminiKeyStatus, error) {
	var status domain.GeminiKeyStatus
	err := s.pool.QueryRow(ctx, `SELECT status FROM gemini_keys WHERE id = $1`, id).Scan(&status)
	return status, mapError(err)
}
