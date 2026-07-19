package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// UserRepository defines persistence operations for Telegram users.
type UserRepository interface {
	FindByTelegramID(ctx context.Context, telegramID int64) (*domain.User, error)
	Create(ctx context.Context, user *domain.User) error
	UpdateLastSeen(ctx context.Context, id int64) error
	// UpdateLanguage persists the user's chosen preferred language.
	UpdateLanguage(ctx context.Context, id int64, language string) error
}
