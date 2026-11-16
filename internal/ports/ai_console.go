package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// AIConsoleRepository persists console sessions, their messages and the
// pending approvals for mutating tool calls.
type AIConsoleRepository interface {
	CreateSession(ctx context.Context, session *domain.AISession) error
	FindSession(ctx context.Context, id int64) (*domain.AISession, error)
	// LatestOpenSession returns the newest open session for a user, or
	// domain.ErrAISessionNotFound.
	LatestOpenSession(ctx context.Context, userID int64) (*domain.AISession, error)
	// CloseSession marks a session closed so the next message starts fresh.
	CloseSession(ctx context.Context, id int64) error
	TouchSession(ctx context.Context, id int64) error

	AppendMessage(ctx context.Context, message *domain.AIMessage) error
	// Messages returns the conversation oldest-first, capped at limit most
	// recent entries (limit <= 0 means no cap).
	Messages(ctx context.Context, sessionID int64, limit int) ([]domain.AIMessage, error)

	CreateAction(ctx context.Context, action *domain.AIAction) error
	FindAction(ctx context.Context, id int64) (*domain.AIAction, error)
	// PendingAction returns the oldest pending action of a session, or
	// domain.ErrAIActionNotFound.
	PendingAction(ctx context.Context, sessionID int64) (*domain.AIAction, error)
	SetActionMessage(ctx context.Context, id, messageID int64) error
	// DecideAction records the outcome. It returns false when the action was
	// no longer pending, so a double tap cannot execute twice.
	DecideAction(ctx context.Context, id int64, status, result string) (bool, error)
	// RecordActionResult stores what actually happened after execution.
	// DecideAction is the atomic gate and cannot be reused for this, because
	// by then the row is no longer pending.
	RecordActionResult(ctx context.Context, id int64, status, result string) error
}
