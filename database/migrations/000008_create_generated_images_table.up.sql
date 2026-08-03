CREATE TABLE generated_images (
    id              BIGSERIAL PRIMARY KEY,
    client_id       BIGINT NOT NULL REFERENCES clients(id) ON DELETE CASCADE,
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    post_draft_id   BIGINT REFERENCES post_drafts(id) ON DELETE SET NULL,
    variation_index INT NOT NULL DEFAULT 0,
    provider        TEXT NOT NULL,
    prompt          TEXT NOT NULL,
    file_path       TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'cached',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_generated_images_client_id ON generated_images(client_id);
CREATE INDEX idx_generated_images_post_draft_id ON generated_images(post_draft_id);
CREATE INDEX idx_generated_images_user_id ON generated_images(user_id);
