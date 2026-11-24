package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// UsageRepository is the append-only ledger of per-user generation costs,
// the basis for credit accounting and future usage-based billing.
type UsageRepository interface {
	// Record appends a usage event and debits the user's credit balance
	// atomically. Events with a non-positive cost are ignored.
	Record(ctx context.Context, event domain.UsageEvent) error
	// Refund credits a previously billed amount back and records it as a
	// negative usage event, so reported spend nets out. It never fails on
	// rounding: amounts at or below zero are ignored.
	Refund(ctx context.Context, userID int64, costUSD float64, provider string) error
	// Report returns the user's spend per kind for the periods starting at
	// bounds, plus all time, computed in a single query.
	Report(ctx context.Context, userID int64, bounds domain.UsageBounds) (*domain.UsageReport, error)
}
