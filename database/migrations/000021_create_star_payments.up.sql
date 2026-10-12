-- Telegram Stars top-ups. telegram_charge_id is unique so a redelivered
-- successful_payment update can never credit the user twice.
CREATE TABLE IF NOT EXISTS star_payments (
    id                 BIGSERIAL PRIMARY KEY,
    user_id            BIGINT NOT NULL REFERENCES users (id),
    telegram_charge_id TEXT NOT NULL UNIQUE,
    stars              INTEGER NOT NULL,
    credit_usd         NUMERIC(12, 6) NOT NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS star_payments_user_id_idx ON star_payments (user_id);
