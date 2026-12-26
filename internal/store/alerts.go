package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type AlertSettings struct {
	Enabled   bool   `json:"enabled"`
	Threshold int    `json:"threshold"`
	Digest    bool   `json:"digest"`
	DigestUTC string `json:"digest_utc"`
}

func (s *Store) AlertSettings(ctx context.Context) (AlertSettings, error) {
	var a AlertSettings
	err := s.pool.QueryRow(ctx, `SELECT enabled, threshold, digest, to_char(digest_utc, 'HH24:MI')
		FROM admin_alert_settings`).Scan(&a.Enabled, &a.Threshold, &a.Digest, &a.DigestUTC)
	return a, err
}

func (s *Store) SaveAlertSettings(ctx context.Context, a AlertSettings) error {
	_, err := s.pool.Exec(ctx, `UPDATE admin_alert_settings SET enabled=$1, threshold=$2,
		digest=$3, digest_utc=$4::text::time`, a.Enabled, a.Threshold, a.Digest, a.DigestUTC)
	return err
}

// ClaimAlert serializes deliveries across replicas. Never trust a cached opt-in here.
func (s *Store) ClaimAlert(ctx context.Context, id int64, category string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `INSERT INTO admin_alert_delivery (recipient, category, next_send)
		SELECT $1, $2, now()+interval '2 minutes' FROM admin_alert_settings
		WHERE enabled AND ($2 <> 'digest' OR (digest AND (now() AT TIME ZONE 'UTC')::time >= digest_utc))
		ON CONFLICT (recipient, category) DO UPDATE SET next_send=excluded.next_send
		WHERE admin_alert_delivery.next_send <= now()`, id, category)
	return tag.RowsAffected() == 1, err
}

func (s *Store) CompleteAlert(ctx context.Context, id int64, category string, until time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE admin_alert_delivery SET next_send=$3 WHERE recipient=$1 AND category=$2`, id, category, until)
	return err
}

type AlertProvider struct {
	Gateway                                        bool
	Name                                           string
	Available, Invalid, Capacity, Remaining        int64
	Requests, Failures, Limited, Prior, Suspicious int64
}

func (s *Store) AlertProviders(ctx context.Context) ([]AlertProvider, error) {
	rows, err := s.pool.Query(ctx, `
		WITH usage AS (
			SELECT upstream_key_id, sum(total_tokens) AS used FROM request_log
			WHERE created_at >= date_trunc('day',now(),'UTC') AND total_tokens > 0
			GROUP BY upstream_key_id
		), inventory AS (
			SELECT k.provider_id, k.status, k.check_result, k.cooldown_until,
			       coalesce(nullif(d.capacity,0),nullif(k.daily_tokens,0),p.default_daily_tokens) AS cap,
			       coalesce(u.used,0) AS used
			FROM upstream_keys k JOIN providers p ON p.id=k.provider_id
			LEFT JOIN upstream_key_daily d ON d.key_id=k.id AND d.day=(now() AT TIME ZONE 'UTC')::date
			LEFT JOIN usage u ON u.upstream_key_id=k.id
		), pool AS (
			SELECT provider_id,
			       count(*) FILTER (WHERE status='active' AND (cooldown_until IS NULL OR cooldown_until <= now())) AS available,
			       count(*) FILTER (WHERE status='invalid' OR (status='active' AND check_result='denied')) AS invalid,
			       sum(cap) FILTER (WHERE status='active') AS capacity,
			       sum(greatest(0,cap-used)) FILTER (WHERE status='active') AS remaining
			FROM inventory GROUP BY provider_id
		), clients AS (
			SELECT provider_id, client_key_id, count(*) FILTER (WHERE recent) AS requests,
			       count(*) FILTER (WHERE recent AND status_code >= 500) AS failures,
			       count(*) FILTER (WHERE recent AND (upstream_status=429 OR attempts_detail @> '[{"status":429}]')) AS limited,
			       count(*) FILTER (WHERE NOT recent) AS prior,
			       count(*) FILTER (WHERE recent AND status_code BETWEEN 400 AND 499 AND client_key_id IS NOT NULL
			           AND coalesce(upstream_status,0)=0) AS rejected
			FROM (SELECT *, created_at >= now()-interval '5 minutes' AS recent FROM request_log
			      WHERE created_at >= now()-interval '35 minutes') l GROUP BY provider_id, client_key_id
		), traffic AS (
			SELECT provider_id,sum(requests) AS requests,sum(failures) AS failures,sum(limited) AS limited,
			       sum(prior) AS prior,max(rejected) AS suspicious FROM clients GROUP BY provider_id
		)
		SELECT p.id IS NULL,coalesce(left(p.name,64),'Шлюз'),coalesce(available,0),coalesce(invalid,0),
		       coalesce(capacity,0),coalesce(remaining,0),coalesce(requests,0),coalesce(failures,0),
		       coalesce(limited,0),coalesce(prior,0),coalesce(suspicious,0)
		FROM (SELECT id,name FROM providers WHERE enabled UNION ALL SELECT NULL,NULL) p
		LEFT JOIN pool k ON k.provider_id=p.id LEFT JOIN traffic t ON t.provider_id IS NOT DISTINCT FROM p.id
		ORDER BY p.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[AlertProvider])
}

type AlertDigest struct {
	Requests, Errors, Limited, Tokens, Clients int64
}

func (s *Store) AlertDigest(ctx context.Context) (AlertDigest, error) {
	var d AlertDigest
	err := s.pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status_code >= 500),
		count(*) FILTER (WHERE status_code=429 OR upstream_status=429 OR attempts_detail @> '[{"status":429}]'),
		coalesce(sum(total_tokens),0),count(DISTINCT client_key_id)
		FROM request_log WHERE created_at >= now()-interval '24 hours'`).Scan(
		&d.Requests, &d.Errors, &d.Limited, &d.Tokens, &d.Clients)
	return d, err
}
