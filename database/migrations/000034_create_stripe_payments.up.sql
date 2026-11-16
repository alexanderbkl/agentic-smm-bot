-- Card payments taken through Stripe Checkout.
--
-- One row per completed Checkout Session. stripe_session_id is UNIQUE so a
-- duplicated webhook delivery can never credit a user twice (the insert is
-- ON CONFLICT DO NOTHING, same defence as star_payments.telegram_charge_id).
CREATE TABLE IF NOT EXISTS stripe_payments (
    id                BIGSERIAL PRIMARY KEY,
    user_id           BIGINT NOT NULL REFERENCES users(id),
    stripe_session_id TEXT NOT NULL UNIQUE,
    amount_cents      BIGINT NOT NULL,
    currency          TEXT NOT NULL,
    credit_usd        NUMERIC(12,6) NOT NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS stripe_payments_user_id_idx ON stripe_payments(user_id);
