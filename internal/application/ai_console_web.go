package application

import (
	"context"
	"errors"
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// SetAIConsoleWeb exposes the console over the REST API. The same instance
// backs the Telegram flow, so the allowlist and the approval rules are
// identical no matter which client is used.
func (w *WebUseCase) SetAIConsoleWeb(console *AIConsole) {
	w.aiConsole = console
}

// AIConsoleState is the whole conversation as the web UI needs it.
type AIConsoleState struct {
	Model    string
	Messages []domain.AIMessage
	Pending  *domain.AIAction
}

// aiWebUser resolves the caller and checks the console allowlist.
func (w *WebUseCase) aiWebUser(ctx context.Context, userID int64) (*domain.User, error) {
	if w.aiConsole == nil || !w.aiConsole.Enabled() {
		return nil, fmt.Errorf("%w: the AI console is not configured", ErrForbidden)
	}
	if w.users == nil {
		return nil, fmt.Errorf("%w: users are not configured", ErrForbidden)
	}
	user, err := w.users.FindByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !w.aiConsole.Allowed(user.TelegramID) {
		return nil, fmt.Errorf("%w: not allowed to use the AI console", ErrForbidden)
	}
	return user, nil
}

// AIConsoleState returns the current conversation for the web UI.
func (w *WebUseCase) AIConsoleState(ctx context.Context, userID int64) (*AIConsoleState, error) {
	user, err := w.aiWebUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	session, err := w.aiConsole.EnsureSession(ctx, user, 0)
	if err != nil {
		return nil, err
	}
	messages, err := w.aiConsole.sessions.Messages(ctx, session.ID, 200)
	if err != nil {
		return nil, err
	}
	pending, err := w.aiConsole.Pending(ctx, user)
	if err != nil {
		return nil, err
	}
	return &AIConsoleState{
		Model:    w.aiConsole.Model(),
		Messages: messages,
		Pending:  pending,
	}, nil
}

// AIConsoleAsk sends a message and returns the reply plus the updated state.
func (w *WebUseCase) AIConsoleAsk(ctx context.Context, userID int64, text string) (*AIReply, error) {
	user, err := w.aiWebUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	return w.aiConsole.Ask(ctx, user, 0, text)
}

// AIConsoleDecide approves or rejects a pending action.
func (w *WebUseCase) AIConsoleDecide(ctx context.Context, userID, actionID int64, approve bool) (*AIReply, error) {
	user, err := w.aiWebUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if approve {
		reply, _, err := w.aiConsole.Approve(ctx, user, actionID)
		return reply, err
	}
	reply, _, err := w.aiConsole.Reject(ctx, user, actionID)
	return reply, err
}

// AIConsoleReset closes the conversation so the next message starts fresh.
func (w *WebUseCase) AIConsoleReset(ctx context.Context, userID int64) error {
	user, err := w.aiWebUser(ctx, userID)
	if err != nil {
		return err
	}
	return w.aiConsole.ResetSession(ctx, user)
}

// AIConsoleAllowed reports whether the console should be offered at all, so
// the web UI can hide the navigation entry.
func (w *WebUseCase) AIConsoleAllowed(ctx context.Context, userID int64) bool {
	_, err := w.aiWebUser(ctx, userID)
	return err == nil
}

var _ = errors.Is
