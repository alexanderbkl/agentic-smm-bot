-- Referral balance: commissions earned from referred users' generations are
-- credited here (withdrawable as cash or redeemable as bot credit) instead of
-- directly to credit_balance_usd.
ALTER TABLE users
    ADD COLUMN referral_balance_usd NUMERIC(12, 6) NOT NULL DEFAULT 0,
    ADD CONSTRAINT users_referral_balance_nonneg CHECK (referral_balance_usd >= 0);

-- Cash withdrawal tickets. status:
-- 'pending' (awaiting admin), 'info_requested' (admin asked the user for more
-- data), 'completed' (paid out manually; balance deducted), 'rejected'
-- (admin discarded), 'cancelled' (user withdrew the request).
-- details holds the method-specific payout data as JSON.
CREATE TABLE IF NOT EXISTS withdrawal_requests (
    id          BIGSERIAL PRIMARY KEY,
    user_id     BIGINT NOT NULL REFERENCES users (id),
    method      TEXT NOT NULL,
    amount_usd  NUMERIC(12, 2) NOT NULL,
    details     JSONB NOT NULL DEFAULT '{}'::jsonb,
    status      TEXT NOT NULL DEFAULT 'pending',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT withdrawal_requests_method_check CHECK (method IN ('paypal', 'bank', 'crypto', 'bizum')),
    CONSTRAINT withdrawal_requests_status_check CHECK (status IN ('pending', 'info_requested', 'completed', 'rejected', 'cancelled')),
    CONSTRAINT withdrawal_requests_amount_check CHECK (amount_usd > 0)
);

CREATE INDEX IF NOT EXISTS withdrawal_requests_status_idx ON withdrawal_requests (status, id);
CREATE INDEX IF NOT EXISTS withdrawal_requests_user_id_idx ON withdrawal_requests (user_id, id);

-- Conversation between the user and the admins about one request.
CREATE TABLE IF NOT EXISTS withdrawal_messages (
    id          BIGSERIAL PRIMARY KEY,
    request_id  BIGINT NOT NULL REFERENCES withdrawal_requests (id) ON DELETE CASCADE,
    author      TEXT NOT NULL,
    body        TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT withdrawal_messages_author_check CHECK (author IN ('admin', 'user'))
);

CREATE INDEX IF NOT EXISTS withdrawal_messages_request_idx ON withdrawal_messages (request_id, id);
