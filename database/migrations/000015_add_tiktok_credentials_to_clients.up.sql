ALTER TABLE clients
    ADD COLUMN tiktok_open_id VARCHAR(255),
    ADD COLUMN tiktok_access_token TEXT,
    ADD COLUMN tiktok_token_expires_at TIMESTAMPTZ;
