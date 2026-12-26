package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"randamu/internal/domain"
)

type AccountPolicy struct {
	Rank         string     `json:"rank"`
	PremiumUntil *time.Time `json:"premium_until"`
	domain.ClientKeyLimits
}

type Account struct {
	domain.User
	domain.ClientKeyLimits
	EffectiveRank string     `json:"effective_rank"`
	PremiumUntil  *time.Time `json:"premium_until"`
	Suspended     bool       `json:"suspended"`
	RevokedAt     *time.Time `json:"sessions_revoked_at"`
	Protected     bool       `json:"protected"`
}

type AccountNote struct {
	ID        int64     `json:"id"`
	Author    int64     `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

type AccountProfile struct {
	Account
	domain.CharacterProfile
	Keys          int           `json:"client_keys"`
	Contributions int           `json:"contributions"`
	Requests      int64         `json:"requests"`
	Today         int64         `json:"requests_today"`
	Tokens        int64         `json:"tokens"`
	TokensToday   int64         `json:"tokens_today"`
	TokensMonth   int64         `json:"tokens_month"`
	LastRequest   *time.Time    `json:"last_request"`
	Notes         []AccountNote `json:"notes"`
}

const accountSelect = `SELECT id, coalesce(email,''), name, rank, telegram_id, service, created_at,
	` + effectiveRank + `, premium_until, suspended, sessions_revoked_at,
	account_rpm, account_rpd, account_daily_tokens, account_monthly_tokens,
	rank='admin' OR EXISTS (SELECT 1 FROM admin_staff s WHERE s.telegram_id=users.telegram_id)
	FROM users WHERE email IS DISTINCT FROM 'agent@randamu.local'`

func scanAccount(row pgx.Row) (Account, error) {
	var a Account
	err := row.Scan(&a.ID, &a.Email, &a.Name, &a.Rank, &a.TelegramID, &a.Service, &a.CreatedAt,
		&a.EffectiveRank, &a.PremiumUntil, &a.Suspended, &a.RevokedAt,
		&a.RPM, &a.RPD, &a.DailyTokens, &a.MonthlyTokens, &a.Protected)
	return a, mapError(err)
}

func (s *Store) Accounts(ctx context.Context, query string, offset int) ([]Account, error) {
	rows, err := s.pool.Query(ctx, accountSelect+` AND ($1::text='' OR
		strpos(lower(name),lower($1))>0 OR strpos(lower(email),lower($1))>0 OR
		strpos(telegram_id::text,$1)>0 OR strpos(id::text,lower($1))>0)
		ORDER BY created_at DESC,id LIMIT 26 OFFSET $2`, query, offset)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	accounts := make([]Account, 0, 26)
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, a)
	}
	return accounts, mapError(rows.Err())
}

func (s *Store) Account(ctx context.Context, id uuid.UUID) (Account, error) {
	return scanAccount(s.pool.QueryRow(ctx, accountSelect+` AND id=$1`, id))
}

func (s *Store) AccountProfile(ctx context.Context, a Account) (AccountProfile, error) {
	p := AccountProfile{Account: a, Notes: []AccountNote{}}
	var err error
	p.CharacterProfile, err = s.GetCharacter(ctx, a.ID)
	if err != nil {
		return p, err
	}
	err = s.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM client_keys WHERE user_id=$1 AND revoked_at IS NULL),
		(SELECT count(*) FROM upstream_keys WHERE owner_user_id=$1 AND status='active'),
		count(*), count(*) FILTER (WHERE l.created_at >= `+utcDay+`), coalesce(sum(l.total_tokens),0),
		coalesce(sum(l.total_tokens) FILTER (WHERE l.created_at >= `+utcDay+`),0),
		coalesce(sum(l.total_tokens) FILTER (WHERE l.created_at >= `+utcMonth+`),0), max(l.created_at)
		FROM request_log l JOIN client_keys c ON c.id=l.client_key_id WHERE c.user_id=$1`, a.ID).
		Scan(&p.Keys, &p.Contributions, &p.Requests, &p.Today, &p.Tokens, &p.TokensToday, &p.TokensMonth, &p.LastRequest)
	if err != nil {
		return p, mapError(err)
	}
	rows, err := s.pool.Query(ctx, `SELECT id,author,body,created_at FROM account_notes WHERE user_id=$1 ORDER BY id DESC LIMIT 100`, a.ID)
	if err != nil {
		return p, mapError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var n AccountNote
		if err := rows.Scan(&n.ID, &n.Author, &n.Body, &n.CreatedAt); err != nil {
			return p, mapError(err)
		}
		p.Notes = append(p.Notes, n)
	}
	return p, mapError(rows.Err())
}

func (s *Store) AddAccountNote(ctx context.Context, id uuid.UUID, author int64, body string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO account_notes(user_id,author,body) VALUES($1,$2,$3)`, id, author, body)
	return mapError(err)
}

const editableAccount = ` WHERE id=$1 AND rank<>'admin' AND email IS DISTINCT FROM 'agent@randamu.local'
	AND NOT EXISTS (SELECT 1 FROM admin_staff s WHERE s.telegram_id=users.telegram_id)`

func (s *Store) UpdateAccountPolicy(ctx context.Context, id uuid.UUID, p AccountPolicy) error {
	return s.editAccount(ctx, `UPDATE users SET rank=$2,premium_until=$3,account_rpm=$4,account_rpd=$5,
		account_daily_tokens=$6,account_monthly_tokens=$7`, id, p.Rank, p.PremiumUntil, p.RPM, p.RPD, p.DailyTokens, p.MonthlyTokens)
}

// A nil suspension revokes sessions without changing the existing suspension.
func (s *Store) RevokeAccountSessions(ctx context.Context, id uuid.UUID, suspension *bool) error {
	return s.editAccount(ctx, `UPDATE users SET suspended=coalesce($2,suspended),
		session_version=session_version+1,sessions_revoked_at=clock_timestamp()`, id, suspension)
}

func (s *Store) editAccount(ctx context.Context, update string, args ...any) error {
	tag, err := s.pool.Exec(ctx, update+editableAccount, args...)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
