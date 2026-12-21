package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"randomu/internal/domain"
)

// Stats returns aggregate counters for the admin dashboard.
func (s *Store) Stats(ctx context.Context) (domain.Stats, error) {
	var st domain.Stats

	batch := &pgx.Batch{}
	batch.Queue(`SELECT count(*) FROM users`)
	batch.Queue(`SELECT count(*) FROM client_keys WHERE revoked_at IS NULL`)
	batch.Queue(`SELECT status, count(*) FROM gemini_keys GROUP BY status`)
	batch.Queue(`SELECT count(*),
		count(*) FILTER (WHERE status_code >= 400)
		FROM request_log WHERE created_at >= now() - interval '24 hours'`)

	results := s.pool.SendBatch(ctx, batch)
	defer results.Close()

	if err := results.QueryRow().Scan(&st.Users); err != nil {
		return st, mapError(err)
	}
	if err := results.QueryRow().Scan(&st.ClientKeys); err != nil {
		return st, mapError(err)
	}

	rows, err := results.Query()
	if err != nil {
		return st, mapError(err)
	}
	for rows.Next() {
		var status domain.GeminiKeyStatus
		var count int64
		if err := rows.Scan(&status, &count); err != nil {
			rows.Close()
			return st, mapError(err)
		}
		switch status {
		case domain.GeminiKeyActive:
			st.Pool.Active = count
		case domain.GeminiKeyDisabled:
			st.Pool.Disabled = count
		case domain.GeminiKeyInvalid:
			st.Pool.Invalid = count
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return st, mapError(err)
	}

	if err := results.QueryRow().Scan(&st.RequestsLast24h, &st.ErrorsLast24h); err != nil {
		return st, mapError(err)
	}
	return st, nil
}
