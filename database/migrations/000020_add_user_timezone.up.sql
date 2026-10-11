-- IANA timezone name chosen by the user (e.g. 'Europe/Madrid'); empty means
-- not set yet, in which case Telegram scheduling asks the user to pick one.
ALTER TABLE users
    ADD COLUMN timezone TEXT NOT NULL DEFAULT '';
