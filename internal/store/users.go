package store

import (
	"context"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

// CreateUser inserts a new user.
func (s *Store) CreateUser(ctx context.Context, email, name string) (domain.User, error) {
	u := domain.User{ID: uuid.New(), Email: email, Name: name}
	err := s.pool.QueryRow(ctx,
		`INSERT INTO users (id, email, name) VALUES ($1, $2, $3) RETURNING created_at`,
		u.ID, u.Email, u.Name,
	).Scan(&u.CreatedAt)
	return u, mapError(err)
}

// GetOrCreateTelegramUser finds the user bound to a Telegram account or
// creates one. The display name is filled on first login.
func (s *Store) GetOrCreateTelegramUser(ctx context.Context, telegramID int64, name string) (domain.User, error) {
	u := domain.User{ID: uuid.New(), Name: name, TelegramID: &telegramID}
	err := s.pool.QueryRow(ctx,
		`INSERT INTO users (id, telegram_id, name) VALUES ($1, $2, $3)
		 ON CONFLICT (telegram_id) DO UPDATE
		 SET name = CASE WHEN users.name = '' THEN EXCLUDED.name ELSE users.name END
		 RETURNING id, COALESCE(email, ''), name, created_at`,
		u.ID, telegramID, name,
	).Scan(&u.ID, &u.Email, &u.Name, &u.CreatedAt)
	return u, mapError(err)
}

// ListUsers returns all users ordered by creation time.
func (s *Store) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, COALESCE(email, ''), name, created_at, telegram_id
		 FROM users ORDER BY created_at`)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	users := make([]domain.User, 0)
	for rows.Next() {
		var u domain.User
		if err := rows.Scan(&u.ID, &u.Email, &u.Name, &u.CreatedAt, &u.TelegramID); err != nil {
			return nil, mapError(err)
		}
		users = append(users, u)
	}
	return users, mapError(rows.Err())
}
