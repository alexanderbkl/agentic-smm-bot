package ports

import (
	"context"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// APITokenRepository persists hashed personal API tokens (domain.APIToken).
type APITokenRepository interface {
	Create(ctx context.Context, token *domain.APIToken) error
	ListByUserID(ctx context.Context, userID int64) ([]domain.APIToken, error)
	// Delete removes the user's token, returning domain.ErrAPITokenNotFound
	// if it doesn't exist or belongs to another user.
	Delete(ctx context.Context, userID, id int64) error
	// GetByHash returns domain.ErrAPITokenNotFound if no token matches.
	GetByHash(ctx context.Context, tokenHash string) (*domain.APIToken, error)
	UpdateLastUsed(ctx context.Context, id int64, usedAt time.Time) error
}
