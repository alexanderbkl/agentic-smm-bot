ALTER TABLE clients
    ADD COLUMN tiktok_refresh_token TEXT,
    ADD COLUMN tiktok_refresh_token_expires_at TIMESTAMPTZ;
