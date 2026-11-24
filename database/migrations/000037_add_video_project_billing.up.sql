-- Video Studio billing: remember what a project was charged so a permanently
-- failed run can be refunded exactly once, and so a retry after a refund is
-- not refunded again.
ALTER TABLE video_projects
    ADD COLUMN IF NOT EXISTS charged_usd numeric(10, 4) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS refunded_at timestamptz;
