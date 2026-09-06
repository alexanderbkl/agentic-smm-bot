ALTER TABLE clients
    DROP COLUMN IF EXISTS tiktok_open_id,
    DROP COLUMN IF EXISTS tiktok_access_token,
    DROP COLUMN IF EXISTS tiktok_token_expires_at;
