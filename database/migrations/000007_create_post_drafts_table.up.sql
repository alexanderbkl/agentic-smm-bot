CREATE TABLE post_drafts (
    id           BIGSERIAL PRIMARY KEY,
    client_id    BIGINT NOT NULL REFERENCES clients(id) ON DELETE CASCADE,
    user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    variation    INT NOT NULL DEFAULT 0,
    caption      TEXT NOT NULL,
    hashtags     TEXT NOT NULL DEFAULT '',
    image_prompt TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'draft',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_post_drafts_client_id ON post_drafts(client_id);
CREATE INDEX idx_post_drafts_user_id ON post_drafts(user_id);
