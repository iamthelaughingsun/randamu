-- Users contribute their own upstream API keys to the pool and get a share of
-- the inference those keys provide. Ranks:
--   user    - regular contributor: gets 70% of the capacity of their keys
--   premium - closed circle: unlimited inference
--   admin   - operator: unlimited inference
ALTER TABLE users ADD COLUMN rank text NOT NULL DEFAULT 'user'
    CHECK (rank IN ('user', 'premium', 'admin'));

-- Expected tokens/day one key of the provider can serve (0 = unlimited/unknown).
ALTER TABLE providers ADD COLUMN default_daily_tokens bigint NOT NULL DEFAULT 0;
-- Per-key override of the provider default (0 = use provider default).
ALTER TABLE upstream_keys ADD COLUMN daily_tokens bigint NOT NULL DEFAULT 0;

-- Observed capacity of a key per UTC day: tokens served before the upstream
-- reported a quota error (429). Used to learn how much inference a key gives.
CREATE TABLE upstream_key_daily (
    key_id     uuid NOT NULL REFERENCES upstream_keys (id) ON DELETE CASCADE,
    day        date NOT NULL,
    tokens     bigint NOT NULL DEFAULT 0,
    quota_hits integer NOT NULL DEFAULT 0,
    capacity   bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (key_id, day)
);

CREATE INDEX IF NOT EXISTS request_log_upstream_key_idx
    ON request_log (upstream_key_id, created_at DESC);
