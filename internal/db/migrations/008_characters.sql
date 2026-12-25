ALTER TABLE users ADD COLUMN character_data jsonb;

-- Keep credit after a key leaves the pool. The deduplication token is scoped
-- to its owner; it stores neither the credential nor the pool fingerprint.
CREATE TABLE character_credits (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token bytea NOT NULL,
    PRIMARY KEY (user_id, token)
);

CREATE FUNCTION character_credit(uuid, text) RETURNS bytea
    LANGUAGE sql IMMUTABLE STRICT AS $$
        SELECT sha256(convert_to($1::text || ':' || $2, 'UTF8'))
    $$;

INSERT INTO character_credits (user_id, token)
SELECT DISTINCT owner_user_id, character_credit(owner_user_id, key_fingerprint)
FROM upstream_keys WHERE owner_user_id IS NOT NULL AND status = 'active';
