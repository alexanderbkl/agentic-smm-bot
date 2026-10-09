package postgres

import (
	"context"
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"gorm.io/gorm"
)

// UsageRepository persists the usage_events ledger.
type UsageRepository struct {
	db *gorm.DB
}

func NewUsageRepository(db *gorm.DB) *UsageRepository {
	return &UsageRepository{db: db}
}

func (r *UsageRepository) Record(ctx context.Context, event domain.UsageEvent) error {
	return recordUsage(ctx, r.db, event.UserID, event.Kind, event.Provider, &event.CostUSD)
}

func (r *UsageRepository) SummarizeByUser(ctx context.Context, userID int64) (*domain.UsageSummary, error) {
	var rows []struct {
		Kind    string
		Count   int64
		CostUSD float64
	}
	err := r.db.WithContext(ctx).Raw(
		`SELECT kind, COUNT(*) AS count, COALESCE(SUM(cost_usd), 0) AS cost_usd
		 FROM usage_events WHERE user_id = ? GROUP BY kind ORDER BY kind`, userID,
	).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("summarize usage: %w", err)
	}
	summary := &domain.UsageSummary{UserID: userID, ByKind: []domain.UsageKindTotal{}}
	for _, row := range rows {
		summary.TotalUSD += row.CostUSD
		summary.ByKind = append(summary.ByKind, domain.UsageKindTotal{Kind: row.Kind, Count: row.Count, CostUSD: row.CostUSD})
	}
	return summary, nil
}

// recordUsage inserts a ledger row; nil or non-positive costs are skipped.
func recordUsage(ctx context.Context, db *gorm.DB, userID int64, kind, provider string, cost *float64) error {
	if cost == nil || *cost <= 0 {
		return nil
	}
	if err := db.WithContext(ctx).Exec(
		`INSERT INTO usage_events (user_id, kind, provider, cost_usd) VALUES (?, ?, ?, ?)`,
		userID, kind, provider, *cost,
	).Error; err != nil {
		return fmt.Errorf("record usage: %w", err)
	}
	return nil
}
