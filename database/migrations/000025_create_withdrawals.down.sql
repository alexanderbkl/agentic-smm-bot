DROP TABLE IF EXISTS withdrawal_messages;
DROP TABLE IF EXISTS withdrawal_requests;
ALTER TABLE users
    DROP CONSTRAINT IF EXISTS users_referral_balance_nonneg,
    DROP COLUMN IF EXISTS referral_balance_usd;
