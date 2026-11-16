-- AI console: a chat session with an agent that can inspect and operate this
-- server. Three tables so a conversation survives a restart and every
-- dangerous action is recorded with who approved it.
--
-- The agent never runs anything destructive without a human tap: tools are
-- classified read-only or mutating, and a mutating call parks here as a
-- pending row until the owner approves or rejects it.
CREATE TABLE IF NOT EXISTS ai_sessions (
    id         BIGSERIAL PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    chat_id    BIGINT NOT NULL,
    title      TEXT NOT NULL DEFAULT '',
    status     TEXT NOT NULL DEFAULT 'open',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS ai_sessions_user_created_idx
    ON ai_sessions(user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS ai_messages (
    id           BIGSERIAL PRIMARY KEY,
    session_id   BIGINT NOT NULL REFERENCES ai_sessions(id) ON DELETE CASCADE,
    -- user | assistant | tool. System prompts are built at runtime, not stored.
    role         TEXT NOT NULL,
    content      TEXT NOT NULL DEFAULT '',
    tool_name    TEXT NOT NULL DEFAULT '',
    tool_call_id TEXT NOT NULL DEFAULT '',
    -- Full tool call payload for assistant turns, so a resumed loop can
    -- replay exactly what the model asked for.
    tool_calls   JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS ai_messages_session_idx
    ON ai_messages(session_id, id);

CREATE TABLE IF NOT EXISTS ai_actions (
    id         BIGSERIAL PRIMARY KEY,
    session_id BIGINT NOT NULL REFERENCES ai_sessions(id) ON DELETE CASCADE,
    tool       TEXT NOT NULL,
    -- Human-readable rendering of the call, computed once at creation so the
    -- Telegram and web approval prompts cannot drift apart.
    summary    TEXT NOT NULL DEFAULT '',
    args       JSONB NOT NULL DEFAULT '{}'::jsonb,
    -- pending | approved | rejected | failed
    status     TEXT NOT NULL DEFAULT 'pending',
    result     TEXT NOT NULL DEFAULT '',
    -- Telegram message holding the approve/reject keyboard, so it can be
    -- edited once decided instead of leaving a stale button behind.
    message_id BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS ai_actions_session_status_idx
    ON ai_actions(session_id, status);
