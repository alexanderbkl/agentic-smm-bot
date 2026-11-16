-- Persists long-form video uploads processed by the Video Studio pipeline:
-- automatic transcription (whisper.cpp), translation into the four UI
-- languages, LLM video analysis and extraction of short vertical clips.
--
-- The JSONB columns keep the pipeline's structured output (timed words and
-- segments, per-language translations, analysis, shorts and rendered asset
-- paths) without adding a table per artifact; the repository owns the
-- (de)serialization, mirroring content_engine_sessions.
CREATE TABLE video_projects (
    id                BIGSERIAL PRIMARY KEY,
    user_id           BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    client_id         BIGINT REFERENCES clients (id) ON DELETE SET NULL,
    title             TEXT NOT NULL DEFAULT '',
    source_filename   TEXT NOT NULL DEFAULT '',
    source_path       TEXT NOT NULL DEFAULT '',
    source_size_bytes BIGINT NOT NULL DEFAULT 0,
    duration_seconds  DOUBLE PRECISION NOT NULL DEFAULT 0,
    width             INTEGER NOT NULL DEFAULT 0,
    height            INTEGER NOT NULL DEFAULT 0,
    status            TEXT NOT NULL DEFAULT 'uploaded',
    language          TEXT NOT NULL DEFAULT '',
    error_message     TEXT NOT NULL DEFAULT '',
    transcript        JSONB NOT NULL DEFAULT '{}'::jsonb,
    translations      JSONB NOT NULL DEFAULT '{}'::jsonb,
    captions          JSONB NOT NULL DEFAULT '{}'::jsonb,
    analysis          JSONB NOT NULL DEFAULT '{}'::jsonb,
    shorts            JSONB NOT NULL DEFAULT '[]'::jsonb,
    assets            JSONB NOT NULL DEFAULT '{}'::jsonb,
    metadata          JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at        TIMESTAMPTZ
);

CREATE INDEX idx_video_projects_user_created
    ON video_projects (user_id, created_at DESC, id DESC)
    WHERE deleted_at IS NULL;

CREATE INDEX idx_video_projects_status
    ON video_projects (status)
    WHERE deleted_at IS NULL;
