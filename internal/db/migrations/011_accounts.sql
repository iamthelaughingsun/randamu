ALTER TABLE users
    ADD COLUMN premium_until timestamptz,
    ADD COLUMN suspended boolean NOT NULL DEFAULT false,
    ADD COLUMN session_version bigint NOT NULL DEFAULT 0,
    ADD COLUMN sessions_revoked_at timestamptz,
    ADD COLUMN account_rpm integer NOT NULL DEFAULT 0 CHECK (account_rpm >= 0),
    ADD COLUMN account_rpd integer NOT NULL DEFAULT 0 CHECK (account_rpd >= 0),
    ADD COLUMN account_daily_tokens bigint NOT NULL DEFAULT 0 CHECK (account_daily_tokens >= 0),
    ADD COLUMN account_monthly_tokens bigint NOT NULL DEFAULT 0 CHECK (account_monthly_tokens >= 0);

CREATE TABLE account_notes (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    author bigint NOT NULL,
    body text NOT NULL CHECK (length(body) BETWEEN 1 AND 2000),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX account_notes_user_idx ON account_notes(user_id, id DESC);
CREATE INDEX users_created_idx ON users(created_at DESC, id);

-- Admission counters are independent of asynchronous request logging.
CREATE TABLE account_requests (
    user_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    minute timestamptz NOT NULL,
    day date NOT NULL,
    minute_count bigint NOT NULL,
    day_count bigint NOT NULL
);

-- Agent requests use a non-authenticating per-user key for usage attribution.
ALTER TABLE client_keys ADD COLUMN agent_usage boolean NOT NULL DEFAULT false;
CREATE UNIQUE INDEX client_keys_agent_usage_idx ON client_keys(user_id) WHERE agent_usage;
