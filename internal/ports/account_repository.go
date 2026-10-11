package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// AccountRepository exposes users' roles and credit balances.
type AccountRepository interface {
	// Get returns the account of the user with the given internal ID, or
	// domain.ErrUserNotFound.
	Get(ctx context.Context, userID int64) (*domain.Account, error)
	// ListUsers returns one page of users plus the total match count.
	// query matches (case-insensitive prefix) username/first name, or the
	// exact internal/Telegram ID when numeric; empty lists everyone.
	ListUsers(ctx context.Context, query string, limit, offset int) ([]domain.AdminUserRow, int64, error)
	// SetCreditBalance overwrites the user's remaining credit, or returns
	// domain.ErrUserNotFound.
	SetCreditBalance(ctx context.Context, userID int64, balanceUSD float64) error
}
