DROP INDEX IF EXISTS idx_generated_videos_deleted_at;
ALTER TABLE generated_videos
    DROP COLUMN IF EXISTS deleted_at;

DROP INDEX IF EXISTS idx_generated_images_deleted_at;
ALTER TABLE generated_images
    DROP COLUMN IF EXISTS deleted_at;

DROP INDEX IF EXISTS idx_post_drafts_deleted_at;
ALTER TABLE post_drafts
    DROP COLUMN IF EXISTS deleted_at;
