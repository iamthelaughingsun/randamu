ALTER TABLE upstream_keys
    ADD COLUMN last_checked_at timestamptz,
    ADD COLUMN check_result text NOT NULL DEFAULT 'unknown';
