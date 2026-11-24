package postgres

import (
	"context"
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"gorm.io/gorm"
)

// UsageRepository persists the usage_events ledger and keeps
// users.credit_balance_usd in sync with it.
type UsageRepository struct {
	db *gorm.DB
}

func NewUsageRepository(db *gorm.DB) *UsageRepository {
	return &UsageRepository{db: db}
}

func (r *UsageRepository) Record(ctx context.Context, event domain.UsageEvent) error {
	return recordUsage(ctx, r.db, event.UserID, event.Kind, event.Provider, &event.CostUSD)
}

// Refund credits a previously billed amount back to the user and records the
// negative usage event in the same transaction, so both the balance and the
// reported spend move together.
func (r *UsageRepository) Refund(ctx context.Context, userID int64, costUSD float64, provider string) error {
	if userID == 0 || costUSD <= 0 {
		return nil
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(
			`UPDATE users SET credit_balance_usd = credit_balance_usd + ? WHERE id = ?`,
			costUSD, userID,
		).Error; err != nil {
			return err
		}
		return tx.Exec(
			`INSERT INTO usage_events (user_id, kind, provider, cost_usd) VALUES (?, ?, ?, ?)`,
			userID, domain.UsageKindVideo, provider, -costUSD,
		).Error
	})
	if err != nil {
		return fmt.Errorf("refund usage: %w", err)
	}
	return nil
}

// Report aggregates every period in one pass over the user's ledger rows
// (served by usage_events_user_id_created_at_idx).
func (r *UsageRepository) Report(ctx context.Context, userID int64, bounds domain.UsageBounds) (*domain.UsageReport, error) {
	var rows []struct {
		Kind      string
		DayCount  int64
		DayCost   float64
		WeekCount int64
		WeekCost  float64
		MonthCnt  int64
		MonthCost float64
		TotalCnt  int64
		TotalCost float64
	}
	err := r.db.WithContext(ctx).Raw(`
		SELECT kind,
		  COUNT(*) FILTER (WHERE created_at >= @day) AS day_count,
		  COALESCE(SUM(cost_usd) FILTER (WHERE created_at >= @day), 0) AS day_cost,
		  COUNT(*) FILTER (WHERE created_at >= @week) AS week_count,
		  COALESCE(SUM(cost_usd) FILTER (WHERE created_at >= @week), 0) AS week_cost,
		  COUNT(*) FILTER (WHERE created_at >= @month) AS month_cnt,
		  COALESCE(SUM(cost_usd) FILTER (WHERE created_at >= @month), 0) AS month_cost,
		  COUNT(*) AS total_cnt,
		  COALESCE(SUM(cost_usd), 0) AS total_cost
		FROM usage_events
		WHERE user_id = @user
		GROUP BY kind ORDER BY kind`,
		map[string]any{"user": userID, "day": bounds.Day, "week": bounds.Week, "month": bounds.Month},
	).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("usage report: %w", err)
	}

	report := &domain.UsageReport{UserID: userID}
	for _, s := range []*domain.UsageSummary{&report.Day, &report.Week, &report.Month, &report.Total} {
		s.UserID = userID
		s.ByKind = []domain.UsageKindTotal{}
	}
	add := func(s *domain.UsageSummary, kind string, count int64, cost float64) {
		if count == 0 {
			return
		}
		s.TotalUSD += cost
		s.ByKind = append(s.ByKind, domain.UsageKindTotal{Kind: kind, Count: count, CostUSD: cost})
	}
	for _, row := range rows {
		add(&report.Day, row.Kind, row.DayCount, row.DayCost)
		add(&report.Week, row.Kind, row.WeekCount, row.WeekCost)
		add(&report.Month, row.Kind, row.MonthCnt, row.MonthCost)
		add(&report.Total, row.Kind, row.TotalCnt, row.TotalCost)
	}
	return report, nil
}

// recordUsage inserts a ledger row and debits the user's credit balance in
// one transaction, applying the admin-configured markup for the model;
// nil or non-positive costs are skipped.
func recordUsage(ctx context.Context, db *gorm.DB, userID int64, kind, provider string, cost *float64) error {
	if cost == nil || *cost <= 0 {
		return nil
	}
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var percent float64
		if err := tx.Raw(
			`SELECT COALESCE((SELECT percent FROM pricing_markups WHERE kind = ? AND provider = ?), 0)`,
			kind, provider,
		).Row().Scan(&percent); err != nil {
			return err
		}
		billed := domain.ApplyMarkup(*cost, percent)
		if err := tx.Exec(
			`INSERT INTO usage_events (user_id, kind, provider, cost_usd) VALUES (?, ?, ?, ?)`,
			userID, kind, provider, billed,
		).Error; err != nil {
			return err
		}
		if err := tx.Exec(
			`UPDATE users SET credit_balance_usd = credit_balance_usd - ? WHERE id = ?`,
			billed, userID,
		).Error; err != nil {
			return err
		}
		return creditReferrer(tx, userID, kind, provider, domain.ReferralCommission(*cost, billed))
	})
	if err != nil {
		return fmt.Errorf("record usage: %w", err)
	}
	return nil
}

// creditReferrer pays commission to userID's referrer (if any) and records it
// in referral_earnings, inside the caller's transaction.
func creditReferrer(tx *gorm.DB, userID int64, kind, provider string, commission float64) error {
	if commission <= 0 {
		return nil
	}
	var referrers []int64
	if err := tx.Raw(
		`SELECT r.id FROM users u JOIN users r ON r.id = u.referred_by_user_id AND r.deleted_at IS NULL WHERE u.id = ?`, userID,
	).Scan(&referrers).Error; err != nil {
		return err
	}
	if len(referrers) == 0 {
		return nil
	}
	if err := tx.Exec(
		`UPDATE users SET referral_balance_usd = referral_balance_usd + ? WHERE id = ?`, commission, referrers[0],
	).Error; err != nil {
		return err
	}
	return tx.Exec(
		`INSERT INTO referral_earnings (referrer_user_id, referred_user_id, kind, provider, amount_usd) VALUES (?, ?, ?, ?, ?)`,
		referrers[0], userID, kind, provider, commission,
	).Error
}
