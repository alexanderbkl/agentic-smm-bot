INSERT INTO users (telegram_id, username, first_name, status)
VALUES
    (100000001, 'demo_user', 'Demo', 'active')
ON CONFLICT (telegram_id) DO NOTHING;
