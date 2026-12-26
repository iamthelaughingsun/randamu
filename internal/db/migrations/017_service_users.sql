-- Service accounts belong to applications: no Telegram login, created from
-- the admin console, and may have no email.
ALTER TABLE users ADD COLUMN service boolean NOT NULL DEFAULT false;
