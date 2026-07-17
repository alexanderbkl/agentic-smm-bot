CREATE TABLE IF NOT EXISTS user_messages (
    id BIGSERIAL PRIMARY KEY,
    telegram_update_id BIGINT,
    telegram_message_id BIGINT NOT NULL,
    chat_id BIGINT NOT NULL,
    telegram_user_id BIGINT NOT NULL,

    username TEXT,
    first_name TEXT,
    last_name TEXT,
    language_code TEXT,
    is_bot BOOLEAN NOT NULL DEFAULT FALSE,

    message_text TEXT NOT NULL,
    message_entities JSONB,
    is_command BOOLEAN NOT NULL DEFAULT FALSE,
    command TEXT,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,

    message_date TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ,

    CONSTRAINT uq_user_messages_chat_message UNIQUE (chat_id, telegram_message_id),
    CONSTRAINT chk_user_messages_command_format CHECK (command IS NULL OR command LIKE '/%')
);

CREATE INDEX IF NOT EXISTS idx_user_messages_telegram_user_id
    ON user_messages (telegram_user_id);

CREATE INDEX IF NOT EXISTS idx_user_messages_chat_id
    ON user_messages (chat_id);

CREATE INDEX IF NOT EXISTS idx_user_messages_is_command
    ON user_messages (is_command);

CREATE INDEX IF NOT EXISTS idx_user_messages_created_at
    ON user_messages (created_at DESC);

CREATE INDEX IF NOT EXISTS idx_user_messages_deleted_at
    ON user_messages (deleted_at);