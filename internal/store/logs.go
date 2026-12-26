package store

import (
	"context"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

// RequestLogFilter narrows the request log listing.
type RequestLogFilter struct {
	ClientKeyID   *uuid.UUID
	ProviderID    *uuid.UUID
	UpstreamKeyID *uuid.UUID
	UserID        *uuid.UUID
	RequestID     string
	Model         string
	Errors        bool
	Hours         int
	AfterID       int64
	Status        *int
	BeforeID      int64
	Limit         int
}

// ListRequestLogs returns audit entries newest first.
func (s *Store) ListRequestLogs(ctx context.Context, f RequestLogFilter) ([]domain.RequestLogEntry, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	order := "DESC"
	if f.AfterID > 0 {
		order = "ASC"
	}
	rows, err := s.pool.Query(ctx,
		`SELECT l.id, l.request_id, l.client_key_id, l.upstream_key_id, l.provider_id, l.method, l.path,
		        l.model, l.status_code, l.upstream_status, l.attempts, l.latency_ms,
		        l.prompt_tokens, l.total_tokens,
		        CASE WHEN l.error = '' THEN '' WHEN l.attempts = 0 THEN 'gateway'
		             WHEN l.upstream_status >= 400 THEN 'upstream'
		             WHEN l.upstream_status > 0 THEN 'stream' ELSE 'unavailable' END,
		        l.created_at, l.channel, l.ttft_ms, l.tps, l.attempts_detail,
		        c.user_id, coalesce(p.name,''), coalesce(u.rank,'')
		 FROM request_log l
		 LEFT JOIN client_keys c ON c.id=l.client_key_id
		 LEFT JOIN users u ON u.id=c.user_id
		 LEFT JOIN providers p ON p.id=l.provider_id
		 WHERE ($1::uuid IS NULL OR l.client_key_id = $1)
		   AND ($2::uuid IS NULL OR l.provider_id = $2)
		   AND ($3::int IS NULL OR l.status_code = $3)
		   AND ($4::bigint = 0 OR l.id < $4)
		   AND ($6::uuid IS NULL OR l.upstream_key_id = $6)
		   AND ($7::uuid IS NULL OR c.user_id = $7)
		   AND ($8::text = '' OR l.request_id = $8)
		   AND ($9::text = '' OR (left(l.model,200) = left($9,200) AND l.model = $9))
		   AND (NOT $10::boolean OR l.status_code >= 400 OR l.error <> '')
		   AND ($11::int = 0 OR l.created_at >= now() - make_interval(hours => $11))
		   AND l.id > $12
		 ORDER BY l.id `+order+` LIMIT $5`,
		f.ClientKeyID, f.ProviderID, f.Status, f.BeforeID, f.Limit, f.UpstreamKeyID,
		f.UserID, f.RequestID, f.Model, f.Errors, f.Hours, f.AfterID)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	entries := make([]domain.RequestLogEntry, 0)
	for rows.Next() {
		var e domain.RequestLogEntry
		if err := rows.Scan(&e.ID, &e.RequestID, &e.ClientKeyID, &e.UpstreamKeyID, &e.ProviderID,
			&e.Method, &e.Path, &e.Model, &e.StatusCode, &e.UpstreamStatus, &e.Attempts,
			&e.LatencyMS, &e.PromptTokens, &e.TotalTokens, &e.Error, &e.CreatedAt,
			&e.Channel, &e.TTFTMS, &e.TPS, &e.AttemptsDetail, &e.UserID, &e.Provider, &e.Rank); err != nil {
			return nil, mapError(err)
		}
		entries = append(entries, e)
	}
	return entries, mapError(rows.Err())
}
