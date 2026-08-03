ALTER TABLE clients
    DROP COLUMN IF EXISTS instagram_token_expires_at,
    DROP COLUMN IF EXISTS instagram_access_token,
    DROP COLUMN IF EXISTS instagram_account_id;
