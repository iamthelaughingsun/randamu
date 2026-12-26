ALTER TABLE request_log
    ADD COLUMN channel text NOT NULL DEFAULT 'unknown',
    ADD COLUMN ttft_ms integer,
    ADD COLUMN tps double precision,
    ADD COLUMN attempts_detail jsonb;

CREATE INDEX request_log_request_id_idx ON request_log USING hash (request_id);
CREATE INDEX request_log_model_time_idx ON request_log (left(model, 200), created_at DESC);
