CREATE TABLE admin_alert_settings (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    enabled boolean NOT NULL DEFAULT false,
    threshold integer NOT NULL DEFAULT 10 CHECK (threshold BETWEEN 1 AND 100),
    digest boolean NOT NULL DEFAULT false,
    digest_utc time NOT NULL DEFAULT '08:00'
);
INSERT INTO admin_alert_settings DEFAULT VALUES;

-- A short lease covers delivery; successful sends extend it to the next eligible time.
CREATE TABLE admin_alert_delivery (
    recipient bigint NOT NULL CHECK (recipient > 0),
    category text NOT NULL,
    next_send timestamptz NOT NULL,
    PRIMARY KEY (recipient, category)
);
