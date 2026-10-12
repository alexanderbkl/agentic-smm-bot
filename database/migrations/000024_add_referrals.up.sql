-- Referral system. referral_code is the user's deeplink code
-- (t.me/<bot>?start=ref_<code>), generated lazily. referred_by_user_id is set
-- once, when a brand-new user opens the bot through a deeplink.
-- signup_bonus_granted guards the one-time free credit for new users
-- (existing users are backfilled as already granted).
ALTER TABLE users
    ADD COLUMN referral_code TEXT,
    ADD COLUMN referred_by_user_id BIGINT REFERENCES users (id),
    ADD COLUMN signup_bonus_granted BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE users SET signup_bonus_granted = TRUE;

CREATE UNIQUE INDEX IF NOT EXISTS users_referral_code_idx ON users (referral_code) WHERE referral_code IS NOT NULL;
CREATE INDEX IF NOT EXISTS users_referred_by_idx ON users (referred_by_user_id) WHERE referred_by_user_id IS NOT NULL;

-- Ledger of commissions credited to referrers (half of the admin markup
-- charged on each referred user's generation), per model.
CREATE TABLE IF NOT EXISTS referral_earnings (
    id               BIGSERIAL PRIMARY KEY,
    referrer_user_id BIGINT NOT NULL REFERENCES users (id),
    referred_user_id BIGINT NOT NULL REFERENCES users (id),
    kind             TEXT NOT NULL,
    provider         TEXT NOT NULL,
    amount_usd       NUMERIC(12, 6) NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS referral_earnings_referrer_idx ON referral_earnings (referrer_user_id, kind, provider);
