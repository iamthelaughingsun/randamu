package store

import (
	"context"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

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

// GetOrCreateTelegramUser finds the user bound to a Telegram account or
// creates one. The display name is filled on first login.
func (s *Store) GetOrCreateTelegramUser(ctx context.Context, telegramID int64, name string) (domain.User, error) {
	u := domain.User{ID: uuid.New(), Name: name, TelegramID: &telegramID}
	err := s.pool.QueryRow(ctx,
		`INSERT INTO users (id, telegram_id, name) VALUES ($1, $2, $3)
		 ON CONFLICT (telegram_id) DO UPDATE
		 SET name = CASE WHEN users.name = '' THEN EXCLUDED.name ELSE users.name END
		 RETURNING id, COALESCE(email, ''), name, rank, created_at`,
		u.ID, telegramID, name,
	).Scan(&u.ID, &u.Email, &u.Name, &u.Rank, &u.CreatedAt)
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

// SetUserRank changes the rank of a user.
func (s *Store) SetUserRank(ctx context.Context, id uuid.UUID, rank string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE users SET rank = $2 WHERE id = $1`, id, rank)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

const characterColumns = `character_data,
	1 + (SELECT count(*) FROM character_credits WHERE user_id = users.id)`

func (s *Store) GetCharacter(ctx context.Context, id uuid.UUID) (domain.CharacterProfile, error) {
	var profile domain.CharacterProfile
	err := s.pool.QueryRow(ctx, `SELECT `+characterColumns+` FROM users WHERE id = $1`, id).
		Scan(&profile.Character, &profile.HeroLevel)
	return profile, mapError(err)
}

func (s *Store) SaveCharacter(ctx context.Context, id uuid.UUID, hero domain.Character) (domain.CharacterProfile, error) {
	var profile domain.CharacterProfile
	err := s.pool.QueryRow(ctx, `UPDATE users SET character_data = $2 WHERE id = $1 RETURNING `+characterColumns, id, hero).
		Scan(&profile.Character, &profile.HeroLevel)
	return profile, mapError(err)
}

// ListUsers returns all users ordered by creation time.
func (s *Store) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, COALESCE(email, ''), name, rank, created_at, telegram_id
		 FROM users ORDER BY created_at`)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	users := make([]domain.User, 0)
	for rows.Next() {
		var u domain.User
		if err := rows.Scan(&u.ID, &u.Email, &u.Name, &u.Rank, &u.CreatedAt, &u.TelegramID); err != nil {
			return nil, mapError(err)
		}
		users = append(users, u)
	}
	return users, mapError(rows.Err())
}
