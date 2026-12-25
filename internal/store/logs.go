package store

import (
	"context"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

// RequestLogFilter narrows the request log listing.
type RequestLogFilter struct {
	ClientKeyID *uuid.UUID
	ProviderID  *uuid.UUID
	Status      *int
	BeforeID    int64
	Limit       int
}

// ListRequestLogs returns audit entries newest first.
func (s *Store) ListRequestLogs(ctx context.Context, f RequestLogFilter) ([]domain.RequestLogEntry, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, request_id, client_key_id, upstream_key_id, provider_id, method, path,
		        model, status_code, upstream_status, attempts, latency_ms,
		        prompt_tokens, total_tokens, error, created_at
		 FROM request_log
		 WHERE ($1::uuid IS NULL OR client_key_id = $1)
		   AND ($2::uuid IS NULL OR provider_id = $2)
		   AND ($3::int IS NULL OR status_code = $3)
		   AND ($4::bigint = 0 OR id < $4)
		 ORDER BY id DESC
		 LIMIT $5`,
		f.ClientKeyID, f.ProviderID, f.Status, f.BeforeID, f.Limit)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	entries := make([]domain.RequestLogEntry, 0)
	for rows.Next() {
		var e domain.RequestLogEntry
		if err := rows.Scan(&e.ID, &e.RequestID, &e.ClientKeyID, &e.UpstreamKeyID, &e.ProviderID,
			&e.Method, &e.Path, &e.Model, &e.StatusCode, &e.UpstreamStatus, &e.Attempts,
			&e.LatencyMS, &e.PromptTokens, &e.TotalTokens, &e.Error, &e.CreatedAt); err != nil {
			return nil, mapError(err)
		}
		entries = append(entries, e)
	}
	return entries, mapError(rows.Err())
}
