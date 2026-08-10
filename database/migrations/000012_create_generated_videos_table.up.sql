CREATE TABLE generated_videos (
    id                  BIGSERIAL PRIMARY KEY,
    client_id           BIGINT NOT NULL REFERENCES clients(id) ON DELETE CASCADE,
    user_id             BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    post_draft_id       BIGINT REFERENCES post_drafts(id) ON DELETE SET NULL,
    generated_image_id  BIGINT REFERENCES generated_images(id) ON DELETE SET NULL,
    variation_index     INT NOT NULL DEFAULT 0,
    provider            TEXT NOT NULL,
    prompt              TEXT NOT NULL,
    file_path           TEXT NOT NULL,
    status              TEXT NOT NULL DEFAULT 'cached',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_generated_videos_client_id ON generated_videos(client_id);
CREATE INDEX idx_generated_videos_post_draft_id ON generated_videos(post_draft_id);
CREATE INDEX idx_generated_videos_user_id ON generated_videos(user_id);
CREATE INDEX idx_generated_videos_generated_image_id ON generated_videos(generated_image_id);
