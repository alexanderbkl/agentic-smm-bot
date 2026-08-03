ALTER TABLE clients
    ADD COLUMN instagram_account_id VARCHAR(255),
    ADD COLUMN instagram_access_token TEXT,
    ADD COLUMN instagram_token_expires_at TIMESTAMPTZ;
