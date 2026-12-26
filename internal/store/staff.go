package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// StaffMember is a console grant, never a consumer account rank.
type StaffMember struct {
	TelegramID int64      `json:"telegram_id"`
	Role       string     `json:"role"`
	Configured bool       `json:"configured"`
	UpdatedAt  *time.Time `json:"updated_at,omitempty"`
	Version    int64      `json:"-"`
}

func (s *Store) GetStaff(ctx context.Context, id int64) (StaffMember, error) {
	var m StaffMember
	err := s.pool.QueryRow(ctx, `SELECT role, version FROM admin_staff WHERE telegram_id=$1`, id).Scan(&m.Role, &m.Version)
	m.TelegramID = id
	return m, mapError(err)
}

func (s *Store) ListStaff(ctx context.Context) ([]StaffMember, error) {
	rows, err := s.pool.Query(ctx, `SELECT telegram_id, role, updated_at FROM admin_staff ORDER BY telegram_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (StaffMember, error) {
		var m StaffMember
		err := row.Scan(&m.TelegramID, &m.Role, &m.UpdatedAt)
		return m, err
	})
}

// A fresh identity invalidates previous sessions on role changes and re-grants.
func (s *Store) PutStaff(ctx context.Context, id int64, role string) (StaffMember, error) {
	m := StaffMember{TelegramID: id, Role: role}
	err := s.pool.QueryRow(ctx, `INSERT INTO admin_staff (telegram_id, role) VALUES ($1, $2)
		ON CONFLICT (telegram_id) DO UPDATE SET role=excluded.role, version=DEFAULT, updated_at=now()
		RETURNING updated_at, version`, id, role).Scan(&m.UpdatedAt, &m.Version)
	return m, mapError(err)
}

func (s *Store) DeleteStaff(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM admin_staff WHERE telegram_id=$1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// AdminAudit records the actor and action, never request bodies, tokens or query strings.
type AdminAudit struct {
	ID         int64     `json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	TelegramID int64     `json:"telegram_id"`
	Role       string    `json:"role"`
	Method     string    `json:"method"`
	Path       string    `json:"path"`
	Status     int       `json:"status"`
}

func (s *Store) RecordAdminAudit(ctx context.Context, e AdminAudit) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO admin_audit (telegram_id, role, method, path, status)
		VALUES ($1,$2,$3,$4,$5)`, e.TelegramID, e.Role, e.Method, e.Path, e.Status)
	return err
}

func (s *Store) ListAdminAudit(ctx context.Context, limit int) ([]AdminAudit, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, created_at, telegram_id, role, method, path, status
		FROM admin_audit ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[AdminAudit])
}
