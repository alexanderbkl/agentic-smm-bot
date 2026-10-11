package application

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// maxCreditUSD caps what an admin can grant to a single user.
const maxCreditUSD = 100000.0

// ErrInvalidCredit is returned when an admin supplies a negative, non-finite
// or too large credit amount.
var ErrInvalidCredit = errors.New("invalid credit amount")

// usageBounds returns the UTC start of the current day, ISO week (Monday)
// and month relative to now.
func usageBounds(now time.Time) domain.UsageBounds {
	now = now.UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	daysSinceMonday := (int(now.Weekday()) + 6) % 7
	return domain.UsageBounds{
		Day:   day,
		Week:  day.AddDate(0, 0, -daysSinceMonday),
		Month: time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC),
	}
}

// requireCredit fails with *domain.InsufficientCreditError unless the
// user's balance covers estimateUSD. A nil accounts repository disables the
// check (used by tests and deployments without credit accounting).
func requireCredit(ctx context.Context, accounts ports.AccountRepository, userID int64, estimateUSD float64) error {
	if accounts == nil {
		return nil
	}
	acct, err := accounts.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("load account: %w", err)
	}
	if acct.CreditBalanceUSD <= 0 || acct.CreditBalanceUSD < estimateUSD {
		return &domain.InsufficientCreditError{BalanceUSD: acct.CreditBalanceUSD, RequiredUSD: estimateUSD}
	}
	return nil
}

// isAdmin reports whether the user is an admin by Telegram ID allow-list
// or by role.
func isAdmin(adminIDs map[int64]bool, telegramID int64, role string) bool {
	return adminIDs[telegramID] || role == domain.RoleAdmin
}

func toIDSet(ids []int64) map[int64]bool {
	set := make(map[int64]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}

func validCredit(amount float64) bool {
	return !math.IsNaN(amount) && !math.IsInf(amount, 0) && amount >= 0 && amount <= maxCreditUSD
}
