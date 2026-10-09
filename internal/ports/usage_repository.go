package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// UsageRepository is the append-only ledger of per-user generation costs,
// the basis for future usage-based billing.
type UsageRepository interface {
	// Record appends a usage event. Events with a non-positive cost are
	// ignored.
	Record(ctx context.Context, event domain.UsageEvent) error
	// SummarizeByUser returns the user's total spend and a per-kind
	// breakdown.
	SummarizeByUser(ctx context.Context, userID int64) (*domain.UsageSummary, error)
}
