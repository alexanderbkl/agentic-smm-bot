-- LinkedIn credentials (3-legged OAuth, ~60 day access token, no refresh
-- token for standard apps). The access token is TEXT rather than a short
-- VARCHAR because LinkedIn tokens routinely exceed 255 characters.
ALTER TABLE clients
    ADD COLUMN IF NOT EXISTS linkedin_person_urn VARCHAR(255),
    ADD COLUMN IF NOT EXISTS linkedin_access_token TEXT,
    ADD COLUMN IF NOT EXISTS linkedin_token_expires_at TIMESTAMPTZ;

-- LinkedIn-specific caption variant (professional tone, line breaks, up
-- to 3000 chars). Empty falls back to the generic caption.
ALTER TABLE post_drafts
    ADD COLUMN IF NOT EXISTS caption_linkedin TEXT NOT NULL DEFAULT '';
