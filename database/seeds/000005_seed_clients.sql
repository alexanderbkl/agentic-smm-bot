-- Development seed: attaches a demo client to the demo user seeded in
-- 000003_seed_users.sql. No-op if that user does not exist in this environment.
INSERT INTO clients (user_id, name, material, goals, platform, language, status)
SELECT id, 'Demo Client', 'Handmade candles', 'Grow Instagram audience', 'instagram', 'en', 'active'
FROM users
WHERE telegram_id = 100000001
ON CONFLICT DO NOTHING;
