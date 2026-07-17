INSERT INTO campaigns (name, state)
VALUES
    ('Launch Promo', 'draft'),
    ('Retention Campaign', 'active')
ON CONFLICT DO NOTHING;
