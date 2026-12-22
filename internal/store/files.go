package store

import (
	"context"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

// RememberFile records that fileName was created with upstreamKeyID.
func (s *Store) RememberFile(ctx context.Context, fileName string, upstreamKeyID uuid.UUID) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO file_routes (file_name, upstream_key_id) VALUES ($1, $2)
		 ON CONFLICT (file_name) DO UPDATE SET upstream_key_id = EXCLUDED.upstream_key_id`,
		fileName, upstreamKeyID)
	return mapError(err)
}

// FileRoute returns the upstream key associated with a Files API resource.
func (s *Store) FileRoute(ctx context.Context, fileName string) (domain.FileRoute, error) {
	route := domain.FileRoute{FileName: fileName}
	err := s.pool.QueryRow(ctx,
		`SELECT upstream_key_id, created_at FROM file_routes WHERE file_name = $1`, fileName,
	).Scan(&route.UpstreamKeyID, &route.CreatedAt)
	return route, mapError(err)
}

// ForgetFile removes the sticky route after a file is deleted.
func (s *Store) ForgetFile(ctx context.Context, fileName string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM file_routes WHERE file_name = $1`, fileName)
	return mapError(err)
}
