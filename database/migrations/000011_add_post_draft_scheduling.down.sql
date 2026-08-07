DROP INDEX IF EXISTS idx_post_drafts_scheduled_at;
ALTER TABLE post_drafts
    DROP COLUMN IF EXISTS river_job_id,
    DROP COLUMN IF EXISTS scheduled_chat_id,
    DROP COLUMN IF EXISTS scheduled_at;
