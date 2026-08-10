ALTER TABLE post_drafts
    ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_post_drafts_deleted_at
    ON post_drafts (deleted_at);

ALTER TABLE generated_images
    ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_generated_images_deleted_at
    ON generated_images (deleted_at);

ALTER TABLE generated_videos
    ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_generated_videos_deleted_at
    ON generated_videos (deleted_at);
