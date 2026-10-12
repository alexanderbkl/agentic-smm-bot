DROP TABLE IF EXISTS referral_earnings;
DROP INDEX IF EXISTS users_referred_by_idx;
DROP INDEX IF EXISTS users_referral_code_idx;
ALTER TABLE users
    DROP COLUMN IF EXISTS signup_bonus_granted,
    DROP COLUMN IF EXISTS referred_by_user_id,
    DROP COLUMN IF EXISTS referral_code;
