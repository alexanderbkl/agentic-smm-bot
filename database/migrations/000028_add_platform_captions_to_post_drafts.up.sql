-- Platform-specific caption variants (Omni-Channel Splitter). The legacy
-- caption column stays as the generic fallback used when a platform
-- variant is empty (e.g. drafts saved before this migration).
ALTER TABLE post_drafts
    ADD COLUMN caption_instagram TEXT NOT NULL DEFAULT '',
    ADD COLUMN caption_tiktok TEXT NOT NULL DEFAULT '';
