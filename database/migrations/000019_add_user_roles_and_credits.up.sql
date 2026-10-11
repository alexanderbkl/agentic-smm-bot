-- role: 'user' (default) or 'admin'. Admins may also be declared via the
-- ADMIN_TELEGRAM_IDS env var; either source grants admin rights.
-- credit_balance_usd: remaining spendable credit. New users start at 0 and
-- cannot generate anything until an admin grants credit. usage_events rows
-- debit this balance in the same transaction.
ALTER TABLE users
    ADD COLUMN role TEXT NOT NULL DEFAULT 'user',
    ADD COLUMN credit_balance_usd NUMERIC(12, 6) NOT NULL DEFAULT 0;

ALTER TABLE users
    ADD CONSTRAINT users_role_check CHECK (role IN ('user', 'admin'));

-- Prefix-search indexes for the admin user list.
CREATE INDEX IF NOT EXISTS users_username_lower_idx ON users (lower(username) text_pattern_ops);
CREATE INDEX IF NOT EXISTS users_first_name_lower_idx ON users (lower(first_name) text_pattern_ops);
