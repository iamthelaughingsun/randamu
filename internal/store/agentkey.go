package store

import (
	"context"

	"github.com/google/uuid"

	"randamu/internal/authkey"
)

// EnsureAgentClientKey makes sure the internal client key used by the AI
// agent service exists. It belongs to a system user with the admin rank, so
// the agent's LLM calls are not limited by the contribution gate.
func (s *Store) EnsureAgentClientKey(ctx context.Context, plaintext string) error {
	hash := authkey.Hash(plaintext)
	s.agentHash = hash
	var existing uuid.UUID
	err := s.pool.QueryRow(ctx, `SELECT id FROM client_keys WHERE key_hash = $1`, hash).Scan(&existing)
	if err == nil {
		return nil
	}
	if mapError(err) != ErrNotFound {
		return mapError(err)
	}

	var userID uuid.UUID
	err = s.pool.QueryRow(ctx, `SELECT id FROM users WHERE email = 'agent@randamu.local'`).Scan(&userID)
	if mapError(err) == ErrNotFound {
		userID = uuid.New()
		if _, err := s.pool.Exec(ctx,
			`INSERT INTO users (id, email, name, rank) VALUES ($1, 'agent@randamu.local', 'randamu agent', 'admin')`,
			userID); err != nil {
			return mapError(err)
		}
	} else if err != nil {
		return mapError(err)
	}

	prefix := plaintext
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	_, err = s.pool.Exec(ctx,
		`INSERT INTO client_keys (id, user_id, name, key_hash, key_prefix)
		 VALUES ($1, $2, 'agent internal', $3, $4)`,
		uuid.New(), userID, hash, prefix)
	return mapError(err)
}
