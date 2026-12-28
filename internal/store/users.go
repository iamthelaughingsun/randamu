package store

import (
	"context"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

// CreateServiceUser inserts an application service account: it has no
// Telegram login, may have no email, and receives API keys from the admin.
func (s *Store) CreateServiceUser(ctx context.Context, email, name string) (domain.User, error) {
	u := domain.User{ID: uuid.New(), Email: email, Name: name, Rank: domain.RankUser, Service: true}
	err := s.pool.QueryRow(ctx,
		`INSERT INTO users (id, email, name, service) VALUES ($1, NULLIF($2, ''), $3, true)
		 RETURNING email, rank, created_at`,
		u.ID, u.Email, u.Name,
	).Scan(&u.Email, &u.Rank, &u.CreatedAt)
	return u, mapError(err)
}

// CreateUser inserts a new user.
func (s *Store) CreateUser(ctx context.Context, email, name string) (domain.User, error) {
	u := domain.User{ID: uuid.New(), Email: email, Name: name, Rank: domain.RankUser}
	err := s.pool.QueryRow(ctx,
		`INSERT INTO users (id, email, name) VALUES ($1, $2, $3)
		 RETURNING rank, created_at`,
		u.ID, u.Email, u.Name,
	).Scan(&u.Rank, &u.CreatedAt)
	return u, mapError(err)
}

const effectiveRank = `CASE WHEN rank = 'user' AND premium_until > now() THEN 'premium' ELSE rank END`

func (s *Store) LoginTelegramUser(ctx context.Context, telegramID int64, name string, authDate int64) (domain.User, int64, error) {
	u := domain.User{ID: uuid.New(), Name: name, TelegramID: &telegramID}
	var version int64
	err := s.pool.QueryRow(ctx,
		`INSERT INTO users (id, telegram_id, name) VALUES ($1, $2, $3)
		 ON CONFLICT (telegram_id) DO UPDATE
		 SET name = CASE WHEN users.name = '' THEN EXCLUDED.name ELSE users.name END
		 WHERE NOT users.suspended AND (users.sessions_revoked_at IS NULL OR users.sessions_revoked_at < to_timestamp($4))
		 RETURNING id, COALESCE(email, ''), name, `+effectiveRank+`, created_at, session_version`,
		u.ID, telegramID, name, float64(authDate),
	).Scan(&u.ID, &u.Email, &u.Name, &u.Rank, &u.CreatedAt, &version)
	return u, version, mapError(err)
}

func (s *Store) SessionUser(ctx context.Context, telegramID, version int64) (domain.User, error) {
	u := domain.User{TelegramID: &telegramID}
	err := s.pool.QueryRow(ctx, `SELECT id, COALESCE(email, ''), name, `+effectiveRank+`, created_at
		FROM users WHERE telegram_id = $1 AND session_version = $2 AND NOT suspended`, telegramID, version).
		Scan(&u.ID, &u.Email, &u.Name, &u.Rank, &u.CreatedAt)
	return u, mapError(err)
}

// GetTelegramUser returns the non-suspended user bound to a Telegram account.
func (s *Store) GetTelegramUser(ctx context.Context, telegramID int64) (domain.User, error) {
	u := domain.User{TelegramID: &telegramID}
	err := s.pool.QueryRow(ctx,
		`SELECT id, COALESCE(email, ''), name, `+effectiveRank+`, created_at, service
		 FROM users WHERE telegram_id = $1 AND NOT suspended`, telegramID,
	).Scan(&u.ID, &u.Email, &u.Name, &u.Rank, &u.CreatedAt, &u.Service)
	return u, mapError(err)
}

// EnsureTelegramAdmin makes sure the Telegram user exists and has the admin
// rank (used for RANDAMU_TELEGRAM_ADMINS at startup and on admin login).
func (s *Store) EnsureTelegramAdmin(ctx context.Context, telegramID int64) (domain.User, error) {
	u := domain.User{ID: uuid.New(), TelegramID: &telegramID}
	err := s.pool.QueryRow(ctx,
		`INSERT INTO users (id, telegram_id, name, rank) VALUES ($1, $2, '', 'admin')
		 ON CONFLICT (telegram_id) DO UPDATE SET rank = 'admin'
		 RETURNING id, COALESCE(email, ''), name, rank, created_at`,
		u.ID, telegramID,
	).Scan(&u.ID, &u.Email, &u.Name, &u.Rank, &u.CreatedAt)
	return u, mapError(err)
}

// ListUsers returns all users ordered by creation time.
func (s *Store) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, COALESCE(email, ''), name, rank, created_at, telegram_id, service
		 FROM users WHERE email IS DISTINCT FROM 'agent@randamu.local' ORDER BY created_at`)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	users := make([]domain.User, 0)
	for rows.Next() {
		var u domain.User
		if err := rows.Scan(&u.ID, &u.Email, &u.Name, &u.Rank, &u.CreatedAt, &u.TelegramID, &u.Service); err != nil {
			return nil, mapError(err)
		}
		users = append(users, u)
	}
	return users, mapError(rows.Err())
}
