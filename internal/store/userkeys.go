package store

import (
	"context"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

// ListUserClientKeys returns a user's client keys, newest first.
func (s *Store) ListUserClientKeys(ctx context.Context, userID uuid.UUID) ([]domain.ClientKey, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+clientKeyColumns+` FROM client_keys
		 WHERE user_id = $1 AND NOT agent_usage ORDER BY created_at DESC`, userID)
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

// GetUserClientKey returns one client key owned by the user.
func (s *Store) GetUserClientKey(ctx context.Context, userID, id uuid.UUID) (domain.ClientKey, error) {
	return scanClientKey(s.pool.QueryRow(ctx,
		`SELECT `+clientKeyColumns+` FROM client_keys WHERE id = $1 AND user_id = $2 AND NOT agent_usage`, id, userID))
}

// RevokeUserClientKey revokes a client key owned by the user.
func (s *Store) RevokeUserClientKey(ctx context.Context, userID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE client_keys SET revoked_at = now()
		 WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL`, id, userID)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
