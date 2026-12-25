-- Per-client-key quotas. Zero means "no limit"; RPM = 0 falls back to the
-- global RANDAMU_RATE_LIMIT_RPM setting.
ALTER TABLE client_keys
    ADD COLUMN rpm            integer NOT NULL DEFAULT 0,
    ADD COLUMN rpd            integer NOT NULL DEFAULT 0,
    ADD COLUMN daily_tokens   bigint  NOT NULL DEFAULT 0,
    ADD COLUMN monthly_tokens bigint  NOT NULL DEFAULT 0;
