ALTER TABLE clients
    DROP COLUMN IF EXISTS tiktok_refresh_token,
    DROP COLUMN IF EXISTS tiktok_refresh_token_expires_at;
