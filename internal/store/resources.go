package store

import (
	"context"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

// RememberResource records that resourceName was created with upstreamKeyID.
func (s *Store) RememberResource(ctx context.Context, resourceName string, upstreamKeyID uuid.UUID) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO resource_routes (resource_name, upstream_key_id) VALUES ($1, $2)
		 ON CONFLICT (resource_name) DO UPDATE SET upstream_key_id = EXCLUDED.upstream_key_id`,
		resourceName, upstreamKeyID)
	return mapError(err)
}

// ResourceRoute returns the upstream key associated with a provider resource.
func (s *Store) ResourceRoute(ctx context.Context, resourceName string) (domain.ResourceRoute, error) {
	route := domain.ResourceRoute{ResourceName: resourceName}
	err := s.pool.QueryRow(ctx,
		`SELECT upstream_key_id, created_at FROM resource_routes WHERE resource_name = $1`, resourceName,
	).Scan(&route.UpstreamKeyID, &route.CreatedAt)
	return route, mapError(err)
}

// ForgetResource removes the sticky route after a resource is deleted.
func (s *Store) ForgetResource(ctx context.Context, resourceName string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM resource_routes WHERE resource_name = $1`, resourceName)
	return mapError(err)
}
