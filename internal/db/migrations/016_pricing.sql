CREATE TABLE model_prices (
    model text PRIMARY KEY CHECK (octet_length(model) BETWEEN 1 AND 1024),
    input_usd numeric NOT NULL CHECK (input_usd BETWEEN 0 AND 1000000000),
    output_usd numeric NOT NULL CHECK (output_usd BETWEEN 0 AND 1000000000)
);

-- Preserve only lifecycle metadata after a key is removed. No labels or key material.
CREATE TABLE upstream_key_events (
    key_id uuid NOT NULL,
    event text NOT NULL CHECK (event IN ('created', 'deleted')),
    owner_user_id uuid REFERENCES users(id) ON DELETE SET NULL,
    occurred_at timestamptz NOT NULL,
    PRIMARY KEY (key_id, event)
);
CREATE INDEX upstream_key_events_owner_idx ON upstream_key_events(owner_user_id);

CREATE FUNCTION record_upstream_key_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO upstream_key_events VALUES (NEW.id, 'created', NEW.owner_user_id, NEW.created_at);
    ELSE
        INSERT INTO upstream_key_events VALUES (OLD.id, 'deleted', OLD.owner_user_id, now());
    END IF;
    RETURN NULL;
END;
$$;

CREATE TRIGGER upstream_key_lifecycle AFTER INSERT OR DELETE ON upstream_keys
    FOR EACH ROW EXECUTE FUNCTION record_upstream_key_event();

INSERT INTO upstream_key_events SELECT id, 'created', owner_user_id, created_at FROM upstream_keys;
