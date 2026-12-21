package store

import (
	"context"

	"github.com/google/uuid"

	"randomu/internal/domain"
)

// CreateClientKey stores a hashed randomu API key.
func (s *Store) CreateClientKey(ctx context.Context, userID uuid.UUID, name string, keyHash []byte, prefix string) (domain.ClientKey, error) {
	k := domain.ClientKey{ID: uuid.New(), UserID: userID, Name: name, Prefix: prefix}
	err := s.pool.QueryRow(ctx,
		`INSERT INTO client_keys (id, user_id, name, key_hash, key_prefix)
		 VALUES ($1, $2, $3, $4, $5) RETURNING created_at`,
		k.ID, k.UserID, k.Name, keyHash, k.Prefix,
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
		`SELECT id, user_id, name, key_prefix, created_at, revoked_at
		 FROM client_keys ORDER BY created_at DESC`)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	keys := make([]domain.ClientKey, 0)
	for rows.Next() {
		var k domain.ClientKey
		if err := rows.Scan(&k.ID, &k.UserID, &k.Name, &k.Prefix, &k.CreatedAt, &k.RevokedAt); err != nil {
			return nil, mapError(err)
		}
		keys = append(keys, k)
	}
	return keys, mapError(rows.Err())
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
