package store

import (
	"context"
	"encoding/json"
	"time"
)

type DatabaseHealth struct {
	Milliseconds float64 `json:"db_ms"`
	Total        int32   `json:"db_total"`
	Idle         int32   `json:"db_idle"`
	Max          int32   `json:"db_max"`
}

func (s *Store) DatabaseHealth(ctx context.Context) (DatabaseHealth, error) {
	start := time.Now()
	err := s.pool.Ping(ctx)
	elapsed := time.Since(start)
	stat := s.pool.Stat()
	return DatabaseHealth{float64(elapsed) / float64(time.Millisecond), stat.TotalConns(), stat.IdleConns(), stat.MaxConns()}, err
}

// Analytics reads one consistent snapshot, including idle buckets. Percentiles
// omit unmeasured values. Coverage reflects observed routes, not a model catalog.
func (s *Store) Analytics(ctx context.Context, hours int) (json.RawMessage, error) {
	var data json.RawMessage
	err := s.pool.QueryRow(ctx, analyticsSQL, hours).Scan(&data)
	return data, mapError(err)
}

const analyticsSQL = `
WITH bounds AS (
 SELECT now() - make_interval(hours => $1::int) AS since,
        CASE WHEN $1 <= 6 THEN interval '5 minutes' WHEN $1 <= 72 THEN interval '1 hour'
             WHEN $1 <= 336 THEN interval '6 hours' ELSE interval '1 day' END AS step
), accounts AS MATERIALIZED (
 SELECT id, created_at, ` + effectiveRank + ` AS rank, coalesce(nullif(name,''),left(id::text,8)) AS display
 FROM users WHERE email IS DISTINCT FROM 'agent@randamu.local'
), events AS (
 SELECT date_bin(b.step,l.created_at,b.since) AS bucket, l.created_at,
        l.model, l.provider_id, p.name AS provider, l.channel, u.rank, l.status_code,
        u.id AS consumer, u.display AS consumer_name, o.id AS contributor, o.display AS owner_name,
        l.status_code >= 400 OR l.error <> '' AS failed, greatest(l.attempts-1,0) AS retries,
        l.latency_ms, l.ttft_ms, l.tps, l.total_tokens, l.prompt_tokens,
        l.prompt_tokens >= 0 AND l.total_tokens >= l.prompt_tokens AS measured
 FROM request_log l CROSS JOIN bounds b
 LEFT JOIN client_keys c ON c.id=l.client_key_id LEFT JOIN accounts u ON u.id=c.user_id
 LEFT JOIN providers p ON p.id=l.provider_id LEFT JOIN upstream_keys k ON k.id=l.upstream_key_id
 LEFT JOIN accounts o ON o.id=k.owner_user_id
 WHERE l.created_at >= b.since AND l.created_at < now()
), groups AS (
 SELECT CASE WHEN grouping(bucket)=0 THEN 'timeline' WHEN grouping(model)=0 THEN 'models'
             WHEN grouping(provider_id)=0 THEN 'providers' WHEN grouping(channel)=0 THEN 'channels'
             WHEN grouping(rank)=0 THEN 'ranks' WHEN grouping(status_code)=0 THEN 'statuses'
             WHEN grouping(contributor)=0 THEN 'contributors' WHEN grouping(consumer)=0 THEN 'suspicious'
             ELSE 'summary' END AS section,
        bucket, coalesce(model,provider,channel,rank,status_code::text,owner_name,consumer_name,'') AS name,
        coalesce(provider_id,contributor,consumer)::text AS id,
        count(*) AS requests, count(*) FILTER (WHERE failed) AS errors,
        count(*) FILTER (WHERE status_code=429) AS limited,
        coalesce(sum(retries),0) AS retries, coalesce(sum(total_tokens),0) AS tokens,
        count(DISTINCT consumer) AS users, max(created_at) AS last_seen,
        round(avg(latency_ms),1) AS avg_ms,
        percentile_cont(ARRAY[0.5,0.95,0.99]) WITHIN GROUP (ORDER BY latency_ms) AS pct,
        round(avg(ttft_ms),1) AS ttft_ms, round(avg(tps)::numeric,2) AS tps,
        array_agg(DISTINCT provider) FILTER (WHERE provider IS NOT NULL AND NOT failed) AS routes,
        coalesce(sum(prompt_tokens) FILTER (WHERE measured),0) AS input_tokens,
        coalesce(sum(total_tokens-prompt_tokens) FILTER (WHERE measured),0) AS output_tokens,
        count(*) FILTER (WHERE measured) AS measured_requests,
        count(*) FILTER (WHERE retries > 0) AS retried,
        count(*) FILTER (WHERE retries > 0 AND NOT failed) AS recovered
 FROM events
 GROUP BY GROUPING SETS ((),(bucket),(model),(provider_id,provider),(channel),(rank),(status_code),
                         (contributor,owner_name),(consumer,consumer_name))
), priced AS (
 SELECT g.*, CASE WHEN measured_requests > 0 THEN
     (input_tokens*p.input_usd + output_tokens*p.output_usd)/1000000 END AS cost_usd
 FROM groups g LEFT JOIN model_prices p ON g.section='models' AND p.model=g.name
), metrics AS MATERIALIZED (
 SELECT section,bucket,id,name,tokens,requests,errors,
        jsonb_build_object('name',name,'id',coalesce(id,''),'requests',requests,'errors',errors,
            'retries',retries,'tokens',tokens,'users',users,'last_seen',last_seen,'avg_ms',avg_ms,
            'p50_ms',pct[1],'p95_ms',pct[2],'p99_ms',pct[3],'ttft_ms',ttft_ms,'tps',tps,
            'limited',limited,'providers',coalesce(routes,'{}'::text[]),
            'retried',retried,'recovered',recovered,'cost_usd',cost_usd,
            'measured_requests',measured_requests,'input_tokens',input_tokens,'output_tokens',output_tokens) AS stats,
        jsonb_build_object('input_tokens',input_tokens,'output_tokens',output_tokens,
                           'measured_requests',measured_requests) AS economics
 FROM priced
 WHERE (section NOT IN ('contributors','suspicious') OR id IS NOT NULL)
   AND (section <> 'suspicious' OR (errors >= 5 AND errors*2 >= requests) OR limited >= 5)
   AND (section <> 'models' OR name <> '')
), costs AS (
 SELECT sum(cost_usd) AS cost_usd,
        coalesce(sum(measured_requests) FILTER (WHERE cost_usd IS NOT NULL),0) AS priced_requests,
        coalesce(sum(input_tokens+output_tokens) FILTER (WHERE cost_usd IS NOT NULL),0) AS priced_tokens
 FROM priced WHERE section='models'
), lifecycle AS (
 SELECT count(*) FILTER (WHERE event='created' AND occurred_at >= since) AS added,
        count(*) FILTER (WHERE event='deleted' AND occurred_at >= since) AS deleted,
        round(avg(extract(epoch FROM occurred_at-born)/86400) FILTER (WHERE event='deleted' AND occurred_at >= since),2) AS lifetime_days,
        count(DISTINCT owner_user_id) FILTER (WHERE event='created' AND registered >= since) AS converted
 FROM (
   SELECT e.*,a.created_at AS registered,min(occurred_at) OVER (PARTITION BY key_id) AS born
   FROM upstream_key_events e LEFT JOIN accounts a ON a.id=e.owner_user_id
 ) history CROSS JOIN bounds
), registrations AS (
 SELECT date_bin(step,created_at,since) AS bucket,count(*) AS registrations
 FROM accounts CROSS JOIN bounds WHERE created_at >= since GROUP BY 1
), series AS (
 SELECT t AS at, coalesce(m.stats,'{"requests":0,"errors":0,"retries":0,"tokens":0,"users":0,"avg_ms":null,"p50_ms":null,"p95_ms":null,"p99_ms":null,"ttft_ms":null,"tps":null}'::jsonb)
      || jsonb_build_object('at',t,'registrations',coalesce(r.registrations,0)) AS point
 FROM bounds CROSS JOIN LATERAL generate_series(since,now()-interval '1 microsecond',step) AS t
 LEFT JOIN metrics m ON m.section='timeline' AND m.bucket=t
 LEFT JOIN registrations r ON r.bucket=t
), activity AS (
 SELECT c.user_id, max(l.created_at) AS seen
 FROM request_log l JOIN client_keys c ON c.id=l.client_key_id
 WHERE l.created_at >= now()-interval '30 days' GROUP BY c.user_id
), retention AS (
 -- Completed 24-hour return windows for accounts registered in the past 90 days.
 SELECT n,round(100*avg((EXISTS (
    SELECT 1 FROM client_keys c JOIN request_log l ON l.client_key_id=c.id
    WHERE c.user_id=a.id AND l.created_at >= a.created_at + n*interval '24 hours'
      AND l.created_at < a.created_at + (n+1)*interval '24 hours'
 ))::int),1) AS rate
 FROM accounts a CROSS JOIN (VALUES (1),(7),(30)) AS days(n)
 WHERE a.created_at >= now()-interval '90 days' AND a.created_at <= now()-(n+1)*interval '24 hours'
 GROUP BY n
), audience AS (
 SELECT count(*) AS total,count(*) FILTER (WHERE a.created_at >= b.since) AS registrations,
        count(*) FILTER (WHERE seen >= now()-interval '5 minutes') AS online,
        count(*) FILTER (WHERE seen >= now()-interval '24 hours') AS dau,
        count(*) FILTER (WHERE seen >= now()-interval '7 days') AS wau,count(seen) AS mau,
        (SELECT rate FROM retention WHERE n=1) AS d1,(SELECT rate FROM retention WHERE n=7) AS d7,
        (SELECT rate FROM retention WHERE n=30) AS d30
 FROM accounts a CROSS JOIN bounds b LEFT JOIN activity v ON v.user_id=a.id
), inventory AS (
 SELECT p.id,p.name,p.enabled,k.status,k.cooldown_until,k.owner_user_id,
        coalesce(nullif(d.capacity,0),nullif(k.daily_tokens,0),p.default_daily_tokens) AS cap
 FROM providers p LEFT JOIN upstream_keys k ON k.provider_id=p.id
 LEFT JOIN upstream_key_daily d ON d.key_id=k.id AND d.day=(now() AT TIME ZONE 'UTC')::date
), today AS (
 SELECT l.provider_id,c.user_id,grouping(l.provider_id) AS by_user,sum(l.total_tokens) AS used
 FROM request_log l LEFT JOIN client_keys c ON c.id=l.client_key_id
 WHERE l.created_at >= date_trunc('day',now(),'UTC')
 GROUP BY GROUPING SETS ((l.provider_id),(c.user_id))
), shares AS (
 SELECT i.owner_user_id, floor(sum(i.cap)*0.7) AS allowance
 FROM inventory i JOIN accounts a ON a.id=i.owner_user_id AND a.rank='user'
 WHERE i.enabled AND i.status='active' GROUP BY i.owner_user_id
), allocation AS (
 SELECT coalesce(sum(allowance),0) AS personal,
        coalesce(sum(least(coalesce(allowance,0),coalesce(used,0))),0) AS personal_used,
        coalesce(sum(used) FILTER (WHERE a.rank='premium'),0) AS premium_today
 FROM shares s FULL JOIN today t ON t.user_id=s.owner_user_id
 LEFT JOIN accounts a ON a.id=t.user_id
 WHERE t.by_user=1 OR s.owner_user_id IS NOT NULL
), pool AS (
 SELECT i.id,i.name,i.enabled,
        count(*) FILTER (WHERE status='active' AND (cooldown_until IS NULL OR cooldown_until <= now())) AS active,
        count(*) FILTER (WHERE status='active' AND cooldown_until > now()) AS cooling,
        count(*) FILTER (WHERE status='disabled') AS disabled,count(*) FILTER (WHERE status='invalid') AS invalid,
        coalesce(sum(cap) FILTER (WHERE status='active'),0) AS capacity,
        count(*) FILTER (WHERE status='active' AND cap=0) AS unknown_capacity,
        coalesce(t.used,0) AS used_today, round(coalesce(m.tokens,0)*24/$1) AS forecast_24h,
        CASE WHEN i.enabled AND count(*) FILTER (WHERE status='active' AND cap=0)=0
             AND sum(cap) FILTER (WHERE status='active') > 0 THEN
          CASE WHEN coalesce(t.used,0) >= sum(cap) FILTER (WHERE status='active') THEN 0
               WHEN m.tokens > 0 THEN
                 (sum(cap) FILTER (WHERE status='active') - coalesce(t.used,0))*3600*$1/m.tokens END
        END AS seconds_left
 FROM inventory i LEFT JOIN today t ON t.provider_id=i.id
 LEFT JOIN metrics m ON m.section='providers' AND m.id=i.id::text
 GROUP BY i.id,i.name,i.enabled,t.used,m.tokens
), daily AS (
 SELECT coalesce(sum(capacity),0) AS capacity,coalesce(sum(unknown_capacity),0) AS unknown_capacity,
        (SELECT coalesce(sum(used),0) FROM today WHERE by_user=1) AS spent,
        extract(epoch FROM date_trunc('day',now(),'UTC')+interval '24 hours'-now()) AS reset_seconds
 FROM pool WHERE enabled
), lists AS (
 SELECT section,jsonb_agg(stats ORDER BY pos) AS items FROM (
    SELECT section,stats,row_number() OVER (PARTITION BY section ORDER BY
        CASE WHEN section='contributors' THEN tokens WHEN section='suspicious' THEN errors ELSE requests END DESC,
        name,id) AS pos FROM metrics WHERE section NOT IN ('timeline','summary')
 ) ranked WHERE pos <= CASE WHEN section IN ('contributors','suspicious') THEN 30 ELSE 500 END GROUP BY section
)
SELECT jsonb_build_object('hours',$1,'summary',m.stats,'economics',m.economics || to_jsonb(c) || to_jsonb(a) || to_jsonb(d),
 'keys',to_jsonb(k),'prices',coalesce((SELECT jsonb_agg(to_jsonb(p) ORDER BY model) FROM model_prices p),'[]'),
 'timeline',(SELECT jsonb_agg(point ORDER BY at) FROM series),'users',(SELECT to_jsonb(a) FROM audience a),
 'pool',coalesce((SELECT jsonb_agg(to_jsonb(p) ORDER BY name) FROM pool p),'[]'),
 'models','[]'::jsonb,'providers','[]'::jsonb,'channels','[]'::jsonb,'ranks','[]'::jsonb,
 'statuses','[]'::jsonb,'contributors','[]'::jsonb,'suspicious','[]'::jsonb)
 || coalesce((SELECT jsonb_object_agg(section,items) FROM lists),'{}')
FROM metrics m CROSS JOIN costs c CROSS JOIN lifecycle k CROSS JOIN allocation a CROSS JOIN daily d
WHERE m.section='summary'`
