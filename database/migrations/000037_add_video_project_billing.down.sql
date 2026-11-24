ALTER TABLE video_projects
    DROP COLUMN IF EXISTS charged_usd,
    DROP COLUMN IF EXISTS refunded_at;
