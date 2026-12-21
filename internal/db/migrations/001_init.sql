CREATE TABLE users (
    id         uuid PRIMARY KEY,
    email      text NOT NULL UNIQUE,
    name       text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE client_keys (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       text NOT NULL DEFAULT '',
    key_hash   bytea NOT NULL UNIQUE,
    key_prefix text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    revoked_at timestamptz
);

CREATE INDEX client_keys_user_id_idx ON client_keys (user_id);

CREATE TABLE gemini_keys (
    id                   uuid PRIMARY KEY,
    owner_user_id        uuid REFERENCES users (id) ON DELETE SET NULL,
    label                text NOT NULL DEFAULT '',
    key_ciphertext       bytea NOT NULL,
    key_fingerprint      text NOT NULL UNIQUE,
    status               text NOT NULL DEFAULT 'active'
                         CHECK (status IN ('active', 'disabled', 'invalid')),
    cooldown_until       timestamptz,
    last_used_at         timestamptz,
    last_error           text NOT NULL DEFAULT '',
    consecutive_failures integer NOT NULL DEFAULT 0,
    total_requests       bigint NOT NULL DEFAULT 0,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX gemini_keys_pick_idx ON gemini_keys (status, cooldown_until, last_used_at);

CREATE TABLE file_routes (
    file_name      text PRIMARY KEY,
    gemini_key_id  uuid NOT NULL REFERENCES gemini_keys (id) ON DELETE CASCADE,
    created_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX file_routes_key_idx ON file_routes (gemini_key_id);

CREATE TABLE request_log (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    request_id      text NOT NULL,
    client_key_id   uuid REFERENCES client_keys (id) ON DELETE SET NULL,
    gemini_key_id   uuid REFERENCES gemini_keys (id) ON DELETE SET NULL,
    method          text NOT NULL,
    path            text NOT NULL,
    model           text NOT NULL DEFAULT '',
    status_code     integer NOT NULL,
    upstream_status integer NOT NULL,
    attempts        integer NOT NULL DEFAULT 1,
    latency_ms      integer NOT NULL,
    prompt_tokens   bigint,
    total_tokens    bigint,
    error           text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX request_log_created_at_idx ON request_log (created_at DESC);
CREATE INDEX request_log_client_key_idx ON request_log (client_key_id, created_at DESC);
CREATE INDEX request_log_gemini_key_idx ON request_log (gemini_key_id, created_at DESC);
