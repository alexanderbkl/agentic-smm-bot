DROP INDEX IF EXISTS users_first_name_lower_idx;
DROP INDEX IF EXISTS users_username_lower_idx;
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_role_check;
ALTER TABLE users
    DROP COLUMN IF EXISTS credit_balance_usd,
    DROP COLUMN IF EXISTS role;
