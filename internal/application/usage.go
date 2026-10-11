package application

import (
	"context"
	"log"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// recordTextUsage appends an LLM generation cost to the usage ledger. It is
// best-effort: a failure is logged and never fails the user's generation.
func recordTextUsage(ctx context.Context, usage ports.UsageRepository, userID int64, provider string, cost *float64) {
	if usage == nil || cost == nil || userID == 0 {
		return
	}
	err := usage.Record(ctx, domain.UsageEvent{UserID: userID, Kind: domain.UsageKindText, Provider: provider, CostUSD: *cost})
	if err != nil {
		log.Printf("record text usage for user %d: %v", userID, err)
	}
}
