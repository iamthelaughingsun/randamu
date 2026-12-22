-- Providers: every upstream randamu can talk to. A provider has a kind that
-- decides how requests are authenticated:
--   gemini - native Gemini protocol (x-goog-api-key)
--   openai - OpenAI-compatible API (Authorization: Bearer), e.g. Groq,
--            OpenRouter, Cloudflare Workers AI, a local vLLM
CREATE TYPE provider_kind AS ENUM ('gemini', 'openai');

CREATE TABLE providers (
    id             uuid PRIMARY KEY,
    name           text NOT NULL UNIQUE,
    kind           provider_kind NOT NULL,
    base_url       text NOT NULL,
    -- Appended before the forwarded path, e.g. /openai/v1 for Groq when the
    -- client path already carries the version.
    path_prefix    text NOT NULL DEFAULT '',
    description    text NOT NULL DEFAULT '',
    enabled        boolean NOT NULL DEFAULT true,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX providers_kind_idx ON providers (kind);

INSERT INTO providers (id, name, kind, base_url, path_prefix, description)
VALUES ('00000000-0000-0000-0000-000000000001', 'gemini', 'gemini',
        'https://generativelanguage.googleapis.com', '', 'Google Gemini API');

-- Every pooled upstream key belongs to exactly one provider.
ALTER TABLE gemini_keys ADD COLUMN provider_id uuid REFERENCES providers (id) ON DELETE CASCADE;
UPDATE gemini_keys SET provider_id = '00000000-0000-0000-0000-000000000001';
ALTER TABLE gemini_keys ALTER COLUMN provider_id SET NOT NULL;

-- A key fingerprint is unique per provider, not globally: the same secret can
-- legitimately be configured on two providers.
ALTER TABLE gemini_keys DROP CONSTRAINT IF EXISTS gemini_keys_key_fingerprint_key;
CREATE UNIQUE INDEX gemini_keys_provider_fingerprint_key ON gemini_keys (provider_id, key_fingerprint);

DROP INDEX IF EXISTS gemini_keys_pick_idx;
CREATE INDEX gemini_keys_pick_idx ON gemini_keys (provider_id, status, cooldown_until, last_used_at);

-- request_log records which provider served a request.
ALTER TABLE request_log ADD COLUMN provider_id uuid REFERENCES providers (id) ON DELETE SET NULL;

-- The pool is no longer Gemini-only: rename what the old names lied about.
ALTER TABLE gemini_keys RENAME TO upstream_keys;
ALTER TABLE file_routes RENAME COLUMN gemini_key_id TO upstream_key_id;
ALTER TABLE request_log RENAME COLUMN gemini_key_id TO upstream_key_id;
CREATE INDEX request_log_provider_idx ON request_log (provider_id, created_at DESC);
