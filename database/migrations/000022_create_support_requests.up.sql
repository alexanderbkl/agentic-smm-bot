-- User support petitions sent from the Support button. status:
-- 'open' (new), 'answered' (admin replied), 'resolved', 'discarded'.
CREATE TABLE IF NOT EXISTS support_requests (
    id          BIGSERIAL PRIMARY KEY,
    user_id     BIGINT NOT NULL REFERENCES users (id),
    message     TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'open',
    admin_reply TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT support_requests_status_check CHECK (status IN ('open', 'answered', 'resolved', 'discarded'))
);

CREATE INDEX IF NOT EXISTS support_requests_status_idx ON support_requests (status, id);
CREATE INDEX IF NOT EXISTS support_requests_user_id_idx ON support_requests (user_id);
