ALTER TABLE content_engine_sessions
    DROP CONSTRAINT IF EXISTS content_engine_sessions_kind_check;

ALTER TABLE content_engine_sessions
    DROP COLUMN IF EXISTS metadata;

