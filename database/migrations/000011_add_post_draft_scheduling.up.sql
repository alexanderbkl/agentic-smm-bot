-- Adds scheduling support to post_drafts: a scheduled_at timestamp, a
-- "scheduled" status, and the Telegram chat/user context needed so a River
-- background worker (which has no in-flight Telegram update to reply to)
-- can still notify the user asynchronously once the job runs.
ALTER TABLE post_drafts
    ADD COLUMN scheduled_at   TIMESTAMPTZ,
    ADD COLUMN scheduled_chat_id BIGINT,
    ADD COLUMN river_job_id   BIGINT;

CREATE INDEX idx_post_drafts_scheduled_at ON post_drafts(scheduled_at) WHERE scheduled_at IS NOT NULL;
