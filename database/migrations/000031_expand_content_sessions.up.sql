-- Expands content_engine_sessions beyond post_ideas/newsjack so every
-- Content Engine flow (roast critiques, bulk plans, standalone media) can be
-- persisted, and adds a metadata JSONB column for per-kind payloads that do
-- not fit the variations array: roast critique + draft input (text and/or
-- image data URL), iterative post_modify history ("alternates"), and
-- discarded variants, so they survive page reloads and client switches.

-- metadata is a free-form JSONB object keyed by kind; the repository owns
-- the (de)serialization. NOT NULL DEFAULT '{}' keeps existing rows valid and
-- mirrors the variations column.
ALTER TABLE content_engine_sessions
    ADD COLUMN IF NOT EXISTS metadata JSONB NOT NULL DEFAULT '{}'::jsonb;

-- kind stays TEXT (a native ENUM would require casting existing rows and
-- makes future additions a migration dance), but is now constrained to the
-- known Content Engine flows. bulk_plan and standalone_media are allowed for
-- forward compatibility; only post_ideas, newsjack and roast are written
-- today.
ALTER TABLE content_engine_sessions
    ADD CONSTRAINT content_engine_sessions_kind_check
        CHECK (kind IN ('post_ideas', 'newsjack', 'roast', 'bulk_plan', 'standalone_media'));

