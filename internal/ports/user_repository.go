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
	// UpdateLanguage persists the user's chosen preferred language.
	UpdateLanguage(ctx context.Context, id int64, language string) error
}
