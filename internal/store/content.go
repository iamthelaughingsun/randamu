package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type GuideStep struct {
	Text  string `json:"text"`
	Image string `json:"image,omitempty"`
}

type ProviderGuide struct {
	ID              string      `json:"id"`
	Title           string      `json:"title"`
	Steps           []GuideStep `json:"steps"`
	Cost            string      `json:"cost"`
	Troubleshooting string      `json:"troubleshooting"`
}

type Announcement struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Published bool      `json:"published"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *Store) ProviderGuides(ctx context.Context, id string) ([]ProviderGuide, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, title, steps, cost, troubleshooting
		FROM provider_guides WHERE $1 = '' OR id = $1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ProviderGuide])
}

func (s *Store) UpdateGuide(ctx context.Context, guide ProviderGuide) error {
	tag, err := s.pool.Exec(ctx, `UPDATE provider_guides SET title=$2, steps=$3, cost=$4, troubleshooting=$5 WHERE id=$1`,
		guide.ID, guide.Title, guide.Steps, guide.Cost, guide.Troubleshooting)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) Announcements(ctx context.Context, includeDrafts bool) ([]Announcement, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, title, body, published, updated_at
		FROM announcements WHERE published OR $1 ORDER BY updated_at DESC`, includeDrafts)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Announcement])
}

func (s *Store) SaveAnnouncement(ctx context.Context, a Announcement) (Announcement, error) {
	var row pgx.Row
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
		row = s.pool.QueryRow(ctx, `INSERT INTO announcements (id,title,body,published) VALUES ($1,$2,$3,$4)
			RETURNING updated_at`, a.ID, a.Title, a.Body, a.Published)
	} else {
		row = s.pool.QueryRow(ctx, `UPDATE announcements SET title=$2, body=$3, published=$4, updated_at=now()
			WHERE id=$1 RETURNING updated_at`, a.ID, a.Title, a.Body, a.Published)
	}
	err := row.Scan(&a.UpdatedAt)
	return a, mapError(err)
}

func (s *Store) DeleteAnnouncement(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM announcements WHERE id=$1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
