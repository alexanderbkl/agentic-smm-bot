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
	// SetTimezone stores the user's IANA timezone name.
	SetTimezone(ctx context.Context, userID int64, timezone string) error
	// ListUsers returns one page of users plus the total match count.
	// query matches username/first name case-insensitively: a plain term is a
	// prefix match and '*' acts as a wildcard (e.g. "*smith", "jo*n"). A
	// numeric term also matches the exact internal/Telegram ID. Empty lists
	// everyone.
	ListUsers(ctx context.Context, query string, limit, offset int) ([]domain.AdminUserRow, int64, error)
	// SetCreditBalance overwrites the user's remaining credit, or returns
	// domain.ErrUserNotFound.
	// AddStarPayment records a Telegram Stars payment and adds creditUSD to
	// the user's balance atomically. It is idempotent on chargeID: a repeat
	// returns credited=false without touching the balance.
	AddStarPayment(ctx context.Context, userID int64, chargeID string, stars int, creditUSD float64) (credited bool, err error)
	SetCreditBalance(ctx context.Context, userID int64, balanceUSD float64) error
	// SetRole stores the user's role (domain.RoleUser or domain.RoleAdmin).
	SetRole(ctx context.Context, userID int64, role string) error
	// CountAdmins returns how many active users currently have the admin
	// role. It backs the "never remove the last admin" guard.
	CountAdmins(ctx context.Context) (int, error)
}
