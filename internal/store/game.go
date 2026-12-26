package store

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

type Gear struct {
	Level int    `json:"level"`
	Title string `json:"title"`
	Bonus int    `json:"bonus"`
}

type GameSettings struct {
	Gear   []Gear `json:"gear"`
	Winter bool   `json:"winter"`
}

type GameProfile struct {
	GameSettings
	Cosmetic string `json:"cosmetic,omitempty"`
}

func (s *Store) GameProfile(ctx context.Context, id uuid.UUID) (GameProfile, error) {
	var p GameProfile
	err := s.pool.QueryRow(ctx, `SELECT g.gear,g.winter,u.scarf FROM game_settings g CROSS JOIN users u WHERE u.id=$1`, id).
		Scan(&p.Gear, &p.Winter, &p.Cosmetic)
	return p, mapError(err)
}

func (s *Store) GameOverview(ctx context.Context) (json.RawMessage, error) {
	var data json.RawMessage
	err := s.pool.QueryRow(ctx, `WITH heroes AS MATERIALIZED (
		SELECT u.character_data->>'class' AS class, u.character_data->>'hair' AS coat,
		       1 + (SELECT count(*) FROM character_credits c WHERE c.user_id=u.id) AS level
		FROM users u WHERE u.character_data IS NOT NULL
	) SELECT jsonb_build_object('gear', gear, 'winter', winter, 'total', (SELECT count(*) FROM heroes),
		'classes', (SELECT coalesce(jsonb_object_agg(class,n),'{}') FROM (SELECT class,count(*) n FROM heroes GROUP BY class) c),
		'coats', (SELECT coalesce(jsonb_object_agg(coat,n),'{}') FROM (SELECT coat,count(*) n FROM heroes GROUP BY coat) p),
		'levels', (SELECT coalesce(jsonb_object_agg(level,n),'{}') FROM (SELECT level,count(*) n FROM heroes GROUP BY level) l))
		FROM game_settings`).Scan(&data)
	return data, mapError(err)
}

func (s *Store) SaveGameSettings(ctx context.Context, settings GameSettings) error {
	_, err := s.pool.Exec(ctx, `UPDATE game_settings SET gear=$1, winter=$2`, settings.Gear, settings.Winter)
	return mapError(err)
}

func (s *Store) AwardScarf(ctx context.Context, id uuid.UUID, scarf string) error {
	result, err := s.pool.Exec(ctx, `UPDATE users SET scarf=$2 WHERE id=$1 AND character_data IS NOT NULL`, id, scarf)
	if err != nil {
		return mapError(err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
