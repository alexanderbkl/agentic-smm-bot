-- web_login_tokens backs the "generate a one-time Web UI login link"
-- Telegram flow: the bot creates a short-lived, single-use random token
-- tied to a user, the web frontend exchanges it for a JWT via
-- POST /api/v1/auth/telegram/exchange, and the row is marked used (or
-- simply expires) so it cannot be replayed.
CREATE TABLE web_login_tokens (
    id         BIGSERIAL PRIMARY KEY,
    token      TEXT NOT NULL UNIQUE,
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_web_login_tokens_user_id ON web_login_tokens(user_id);
CREATE INDEX idx_web_login_tokens_expires_at ON web_login_tokens(expires_at);
