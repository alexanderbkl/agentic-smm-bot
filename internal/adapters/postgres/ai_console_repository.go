package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"gorm.io/gorm"
)

// AIConsoleRepository stores console sessions, messages and pending
// approvals with plain SQL: these tables are console-only and do not need
// gorm/gen models.
type AIConsoleRepository struct {
	db *gorm.DB
}

func NewAIConsoleRepository(db *gorm.DB) *AIConsoleRepository {
	return &AIConsoleRepository{db: db}
}

func (r *AIConsoleRepository) CreateSession(ctx context.Context, session *domain.AISession) error {
	err := r.db.WithContext(ctx).Raw(
		`INSERT INTO ai_sessions (user_id, chat_id, title, status)
		 VALUES (?, ?, ?, 'open')
		 RETURNING id, created_at, updated_at`,
		session.UserID, session.ChatID, session.Title,
	).Row().Scan(&session.ID, &session.CreatedAt, &session.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create ai session: %w", err)
	}
	session.Status = "open"
	return nil
}

func (r *AIConsoleRepository) FindSession(ctx context.Context, id int64) (*domain.AISession, error) {
	var rows []domain.AISession
	err := r.db.WithContext(ctx).Raw(
		`SELECT id, user_id, chat_id, title, status, created_at, updated_at
		 FROM ai_sessions WHERE id = ?`, id).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("find ai session: %w", err)
	}
	if len(rows) == 0 {
		return nil, domain.ErrAISessionNotFound
	}
	return &rows[0], nil
}

func (r *AIConsoleRepository) LatestOpenSession(ctx context.Context, userID int64) (*domain.AISession, error) {
	var rows []domain.AISession
	err := r.db.WithContext(ctx).Raw(
		`SELECT id, user_id, chat_id, title, status, created_at, updated_at
		 FROM ai_sessions WHERE user_id = ? AND status = 'open'
		 ORDER BY id DESC LIMIT 1`, userID).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("latest ai session: %w", err)
	}
	if len(rows) == 0 {
		return nil, domain.ErrAISessionNotFound
	}
	return &rows[0], nil
}

func (r *AIConsoleRepository) CloseSession(ctx context.Context, id int64) error {
	return r.db.WithContext(ctx).Exec(
		`UPDATE ai_sessions SET status = 'closed', updated_at = now() WHERE id = ?`, id).Error
}

func (r *AIConsoleRepository) TouchSession(ctx context.Context, id int64) error {
	return r.db.WithContext(ctx).Exec(
		`UPDATE ai_sessions SET updated_at = now() WHERE id = ?`, id).Error
}

func (r *AIConsoleRepository) AppendMessage(ctx context.Context, message *domain.AIMessage) error {
	calls, err := json.Marshal(message.ToolCalls)
	if err != nil {
		return fmt.Errorf("marshal tool calls: %w", err)
	}
	if message.ToolCalls == nil {
		calls = []byte("[]")
	}
	err = r.db.WithContext(ctx).Raw(
		`INSERT INTO ai_messages (session_id, role, content, tool_name, tool_call_id, tool_calls)
		 VALUES (?, ?, ?, ?, ?, ?::jsonb)
		 RETURNING id, created_at`,
		message.SessionID, message.Role, message.Content, message.ToolName, message.ToolCallID, string(calls),
	).Row().Scan(&message.ID, &message.CreatedAt)
	if err != nil {
		return fmt.Errorf("append ai message: %w", err)
	}
	return nil
}

func (r *AIConsoleRepository) Messages(ctx context.Context, sessionID int64, limit int) ([]domain.AIMessage, error) {
	var rows []struct {
		ID         int64
		SessionID  int64
		Role       string
		Content    string
		ToolName   string
		ToolCallID string
		ToolCalls  string
		CreatedAt  interface{}
	}
	query, args := messagesQuery(sessionID, limit)
	if err := r.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("list ai messages: %w", err)
	}
	out := make([]domain.AIMessage, 0, len(rows))
	for _, row := range rows {
		message := domain.AIMessage{
			ID: row.ID, SessionID: row.SessionID, Role: row.Role,
			Content: row.Content, ToolName: row.ToolName, ToolCallID: row.ToolCallID,
		}
		if row.ToolCalls != "" && row.ToolCalls != "[]" {
			if err := json.Unmarshal([]byte(row.ToolCalls), &message.ToolCalls); err != nil {
				return nil, fmt.Errorf("decode tool calls: %w", err)
			}
		}
		out = append(out, message)
	}
	return out, nil
}

// messagesQuery builds the history query. It is a separate function so the
// shape can be unit-tested: an earlier version appended the outer ORDER BY to
// the subquery form as well, which Postgres rejected at runtime.
func messagesQuery(sessionID int64, limit int) (string, []any) {
	const columns = `id, session_id, role, content, tool_name, tool_call_id, tool_calls::text AS tool_calls, created_at`
	if limit > 0 {
		// Newest N, then the outer ORDER BY restores oldest-first for callers.
		return `SELECT * FROM (
		            SELECT ` + columns + `
		            FROM ai_messages WHERE session_id = ? ORDER BY id DESC LIMIT ?
		          ) t ORDER BY id ASC`, []any{sessionID, limit}
	}
	return `SELECT ` + columns + `
	        FROM ai_messages WHERE session_id = ? ORDER BY id ASC`, []any{sessionID}
}

func (r *AIConsoleRepository) CreateAction(ctx context.Context, action *domain.AIAction) error {
	args, err := json.Marshal(action.Args)
	if err != nil {
		return fmt.Errorf("marshal action args: %w", err)
	}
	err = r.db.WithContext(ctx).Raw(
		`INSERT INTO ai_actions (session_id, tool, summary, args, status)
		 VALUES (?, ?, ?, ?::jsonb, 'pending')
		 RETURNING id, created_at`,
		action.SessionID, action.Tool, action.Summary, string(args),
	).Row().Scan(&action.ID, &action.CreatedAt)
	if err != nil {
		return fmt.Errorf("create ai action: %w", err)
	}
	action.Status = domain.AIActionPending
	return nil
}

func (r *AIConsoleRepository) FindAction(ctx context.Context, id int64) (*domain.AIAction, error) {
	var rows []struct {
		ID        int64
		SessionID int64
		Tool      string
		Summary   string
		Args      string
		Status    string
		Result    string
		MessageID int64
	}
	err := r.db.WithContext(ctx).Raw(
		`SELECT id, session_id, tool, summary, args::text AS args, status, result, message_id
		 FROM ai_actions WHERE id = ?`, id).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("find ai action: %w", err)
	}
	if len(rows) == 0 {
		return nil, domain.ErrAIActionNotFound
	}
	row := rows[0]
	action := &domain.AIAction{
		ID: row.ID, SessionID: row.SessionID, Tool: row.Tool, Summary: row.Summary,
		Status: row.Status, Result: row.Result, MessageID: row.MessageID,
	}
	if err := json.Unmarshal([]byte(row.Args), &action.Args); err != nil {
		action.Args = map[string]any{}
	}
	return action, nil
}

func (r *AIConsoleRepository) PendingAction(ctx context.Context, sessionID int64) (*domain.AIAction, error) {
	var id int64
	err := r.db.WithContext(ctx).Raw(
		`SELECT id FROM ai_actions WHERE session_id = ? AND status = 'pending' ORDER BY id ASC LIMIT 1`,
		sessionID).Scan(&id).Error
	if err != nil {
		return nil, fmt.Errorf("pending ai action: %w", err)
	}
	if id == 0 {
		return nil, domain.ErrAIActionNotFound
	}
	return r.FindAction(ctx, id)
}

func (r *AIConsoleRepository) SetActionMessage(ctx context.Context, id, messageID int64) error {
	return r.db.WithContext(ctx).Exec(
		`UPDATE ai_actions SET message_id = ? WHERE id = ?`, messageID, id).Error
}

// RecordActionResult stores the execution outcome on an already-decided row.
func (r *AIConsoleRepository) RecordActionResult(ctx context.Context, id int64, status, result string) error {
	err := r.db.WithContext(ctx).Exec(
		`UPDATE ai_actions SET status = ?, result = ? WHERE id = ?`, status, result, id).Error
	if err != nil {
		return fmt.Errorf("record ai action result: %w", err)
	}
	return nil
}

func (r *AIConsoleRepository) DecideAction(ctx context.Context, id int64, status, result string) (bool, error) {
	res := r.db.WithContext(ctx).Exec(
		`UPDATE ai_actions SET status = ?, result = ?, decided_at = now()
		 WHERE id = ? AND status = 'pending'`, status, result, id)
	if res.Error != nil {
		return false, fmt.Errorf("decide ai action: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

var _ = errors.Is
