ALTER TABLE user_messages
DROP CONSTRAINT IF EXISTS chk_user_messages_command_format;

ALTER TABLE user_messages
ADD CONSTRAINT chk_user_messages_command_format
CHECK (command IS NULL OR command = '' OR command LIKE '/%');