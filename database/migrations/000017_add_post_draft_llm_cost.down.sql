ALTER TABLE post_drafts
    DROP COLUMN IF EXISTS cost_usd,
    DROP COLUMN IF EXISTS llm_provider;
