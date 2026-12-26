package store

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"randamu/internal/domain"
)

// InsertAuditEntries bulk-inserts proxied request records.
func (s *Store) InsertAuditEntries(ctx context.Context, entries []domain.AuditEntry) error {
	if len(entries) == 0 {
		return nil
	}
	rows := make([][]any, len(entries))
	for i, e := range entries {
		rows[i] = []any{
			e.RequestID, nullableUUID(e.ClientKeyID), nullableUUID(e.UpstreamKeyID),
			nullableUUID(e.ProviderID), e.Method, e.Path, e.Model,
			e.StatusCode, e.UpstreamStatus, e.Attempts,
			e.LatencyMS, nullableInt64(e.PromptTokens), nullableInt64(e.TotalTokens),
			e.Error, e.CreatedAt, e.Channel, e.TTFTMS, e.TPS, e.AttemptsDetail,
		}
	}
	_, err := s.pool.CopyFrom(ctx, pgx.Identifier{"request_log"},
		[]string{"request_id", "client_key_id", "upstream_key_id", "provider_id", "method", "path", "model",
			"status_code", "upstream_status", "attempts", "latency_ms", "prompt_tokens",
			"total_tokens", "error", "created_at", "channel", "ttft_ms", "tps", "attempts_detail"},
		pgx.CopyFromRows(rows))
	if err != nil {
		return fmt.Errorf("copy request log: %w", err)
	}
	return nil
}

func nullableUUID(id *uuid.UUID) any {
	if id == nil {
		return nil
	}
	return id.String()
}

func nullableInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}
