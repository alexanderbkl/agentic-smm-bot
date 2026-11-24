package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// UserRepository defines persistence operations for Telegram users.
type UserRepository interface {
	FindByTelegramID(ctx context.Context, telegramID int64) (*domain.User, error)
	// FindByID returns the user with the given internal ID (users.id),
	// used by the web login exchange flow (see application.WebUseCase),
	// which only has the internal user ID stored on the redeemed
	// domain.LoginToken, not the caller's Telegram ID.
	FindByID(ctx context.Context, id int64) (*domain.User, error)
	Create(ctx context.Context, user *domain.User) error
	UpdateLastSeen(ctx context.Context, id int64) error
	// SetAcquisitionSource persists the sanitized /start payload that
	// brought this user in (e.g. "lp_botlist"), so signups can be joined
	// to their activation funnel by channel. Best-effort: callers log and
	// continue if it fails, since attribution must never block signup.
	SetAcquisitionSource(ctx context.Context, id int64, source string) error
	// UpdateLanguage persists the user's chosen preferred language.
	UpdateLanguage(ctx context.Context, id int64, language string) error
}
