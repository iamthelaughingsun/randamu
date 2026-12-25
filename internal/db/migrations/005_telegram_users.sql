-- Self-service users sign in through the Telegram Mini App: email becomes
-- optional and the Telegram account id becomes the login identity.
ALTER TABLE users ALTER COLUMN email DROP NOT NULL;
ALTER TABLE users ADD COLUMN telegram_id bigint UNIQUE;
