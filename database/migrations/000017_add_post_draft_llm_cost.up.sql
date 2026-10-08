ALTER TABLE post_drafts
    ADD COLUMN llm_provider TEXT,
    ADD COLUMN cost_usd NUMERIC(12, 6);
