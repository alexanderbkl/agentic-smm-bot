package postgres

import (
	"context"
	"fmt"

	"gorm.io/gorm"
)

// PricingRepository persists the pricing_markups table.
type PricingRepository struct {
	db *gorm.DB
}

func NewPricingRepository(db *gorm.DB) *PricingRepository {
	return &PricingRepository{db: db}
}

func (r *PricingRepository) Markups(ctx context.Context) (map[string]float64, error) {
	var rows []struct {
		Kind     string
		Provider string
		Percent  float64
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT kind, provider, percent FROM pricing_markups`).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("list markups: %w", err)
	}
	out := make(map[string]float64, len(rows))
	for _, row := range rows {
		out[row.Kind+":"+row.Provider] = row.Percent
	}
	return out, nil
}

func (r *PricingRepository) SetMarkup(ctx context.Context, kind, provider string, percent float64) error {
	err := r.db.WithContext(ctx).Exec(`
		INSERT INTO pricing_markups (kind, provider, percent) VALUES (?, ?, ?)
		ON CONFLICT (kind, provider) DO UPDATE SET percent = EXCLUDED.percent, updated_at = NOW()`,
		kind, provider, percent).Error
	if err != nil {
		return fmt.Errorf("set markup: %w", err)
	}
	return nil
}
