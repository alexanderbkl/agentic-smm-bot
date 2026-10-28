-- Persists in-progress Content Engine generations (raw inputs plus the LLM
-- variations) so the Web UI can restore them after a reload, before any
-- variation is saved as a post_drafts row. Variations are stored as a JSONB
-- array of {caption, caption_instagram, caption_tiktok, hashtags,
-- image_prompt, cost_usd} objects.
CREATE TABLE content_engine_sessions (
    id            BIGSERIAL PRIMARY KEY,
    client_id     BIGINT NOT NULL REFERENCES clients (id) ON DELETE CASCADE,
    user_id       BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind          TEXT NOT NULL DEFAULT 'post_ideas',
    topic         TEXT NOT NULL DEFAULT '',
    instructions  TEXT NOT NULL DEFAULT '',
    language      TEXT NOT NULL DEFAULT '',
    system_prompt TEXT NOT NULL DEFAULT '',
    variations    JSONB NOT NULL DEFAULT '[]'::jsonb,
    status        TEXT NOT NULL DEFAULT 'active',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_content_engine_sessions_client_created
    ON content_engine_sessions (client_id, created_at DESC, id DESC);
