package store

import (
	"context"
	"crypto/subtle"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

// AuthenticateAgent binds only the configured internal credential to a user.
// A revoked, non-secret accounting row lets API and chat share the same ledger.
func (s *Store) AuthenticateAgent(ctx context.Context, hash []byte, userID uuid.UUID) (domain.ClientIdentity, error) {
	var id domain.ClientIdentity
	if len(s.agentHash) == 0 || subtle.ConstantTimeCompare(hash, s.agentHash) != 1 {
		return id, ErrNotFound
	}
	err := s.pool.QueryRow(ctx, `SELECT u.id, coalesce(k.id,'00000000-0000-0000-0000-000000000000'::uuid) FROM users u
		LEFT JOIN client_keys k ON k.user_id=u.id AND k.agent_usage
		WHERE u.id=$1 AND NOT u.suspended AND u.telegram_id IS NOT NULL
		AND EXISTS (SELECT 1 FROM client_keys c JOIN users a ON a.id=c.user_id
			WHERE c.key_hash=$2 AND c.revoked_at IS NULL AND NOT a.suspended AND a.email='agent@randamu.local')`,
		userID, hash).Scan(&id.UserID, &id.KeyID)
	if err != nil {
		return id, mapError(err)
	}
	if id.KeyID == uuid.Nil {
		err = s.pool.QueryRow(ctx, `INSERT INTO client_keys (id,user_id,name,key_hash,key_prefix,revoked_at,agent_usage)
			VALUES ($1,$2,'Agent',uuid_send($1),'',now(),true)
			ON CONFLICT (user_id) WHERE agent_usage DO UPDATE SET agent_usage=true RETURNING id`,
			uuid.New(), userID).Scan(&id.KeyID)
	}
	return id, mapError(err)
}

const utcDay = `date_trunc('day',now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'`
const utcMonth = `date_trunc('month',now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'`

func (s *Store) admitAccount(ctx context.Context, userID uuid.UUID, limits domain.ClientKeyLimits, d domain.QuotaDecision) (domain.QuotaDecision, error) {
	if limits.DailyTokens > 0 || limits.MonthlyTokens > 0 {
		var day, month int64
		err := s.pool.QueryRow(ctx, `SELECT coalesce(sum(l.total_tokens) FILTER (WHERE l.created_at >= `+utcDay+`),0),
			coalesce(sum(l.total_tokens),0) FROM request_log l JOIN client_keys c ON c.id=l.client_key_id
			WHERE c.user_id=$1 AND l.created_at >= `+utcMonth, userID).Scan(&day, &month)
		if err != nil {
			return d, mapError(err)
		}
		if limits.DailyTokens > 0 && day >= limits.DailyTokens {
			d.Reason = "account daily token limit exceeded"
			return d, nil
		}
		if limits.MonthlyTokens > 0 && month >= limits.MonthlyTokens {
			d.Reason = "account monthly token limit exceeded"
			return d, nil
		}
	}
	if limits.RPM == 0 && limits.RPD == 0 {
		return d, nil
	}
	// Atomic across keys and gateway replicas, even before a stream completes.
	tag, err := s.pool.Exec(ctx, `INSERT INTO account_requests AS a VALUES
		($1,date_trunc('minute',now()),(now() AT TIME ZONE 'UTC')::date,1,1)
		ON CONFLICT (user_id) DO UPDATE SET
		minute=greatest(a.minute,excluded.minute), day=greatest(a.day,excluded.day),
		minute_count=CASE WHEN a.minute<excluded.minute THEN 1 ELSE a.minute_count+1 END,
		day_count=CASE WHEN a.day<excluded.day THEN 1 ELSE a.day_count+1 END
		WHERE ($2::bigint=0 OR a.minute<excluded.minute OR a.minute_count<$2)
		AND ($3::bigint=0 OR a.day<excluded.day OR a.day_count<$3)`, userID, limits.RPM, limits.RPD)
	if err != nil {
		return d, mapError(err)
	}
	if tag.RowsAffected() == 0 {
		d.Reason = "account request limit exceeded"
	}
	return d, nil
}
