ALTER TABLE post_drafts
    DROP COLUMN IF EXISTS caption_linkedin;

ALTER TABLE clients
    DROP COLUMN IF EXISTS linkedin_token_expires_at,
    DROP COLUMN IF EXISTS linkedin_access_token,
    DROP COLUMN IF EXISTS linkedin_person_urn;
