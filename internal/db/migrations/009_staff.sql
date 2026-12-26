-- Telegram staff grants are independent of consumer accounts and subscription ranks.
CREATE TABLE admin_staff (
    telegram_id bigint PRIMARY KEY CHECK (telegram_id BETWEEN 1 AND 4503599627370495),
    role text NOT NULL CHECK (role IN ('support', 'moderator', 'admin')),
    version bigint GENERATED ALWAYS AS IDENTITY,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE admin_audit (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    telegram_id bigint NOT NULL,
    role text NOT NULL,
    method text NOT NULL,
    path text NOT NULL,
    status integer NOT NULL
);
