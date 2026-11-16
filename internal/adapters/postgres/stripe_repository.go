package postgres

import (
	"context"
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"gorm.io/gorm"
)

// StripeRepository implements ports.StripePaymentRepository: it records
// card payments and credits the buyer's balance in one transaction.
type StripeRepository struct {
	db *gorm.DB
}

// NewStripeRepository returns a StripeRepository backed by db.
func NewStripeRepository(db *gorm.DB) *StripeRepository {
	return &StripeRepository{db: db}
}

// AddStripePayment inserts the payment (idempotent on stripe_session_id)
// and, only when the insert actually happened, adds credit_usd to the
// user's balance. Mirrors AccountRepository.AddStarPayment.
func (r *StripeRepository) AddStripePayment(ctx context.Context, userID int64, sessionID string, amountCents int64, currency string, creditUSD float64) (bool, error) {
	credited := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Exec(
			`INSERT INTO stripe_payments (user_id, stripe_session_id, amount_cents, currency, credit_usd) VALUES (?, ?, ?, ?, ?) ON CONFLICT (stripe_session_id) DO NOTHING`,
			userID, sessionID, amountCents, currency, creditUSD)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		up := tx.Exec(
			`UPDATE users SET credit_balance_usd = credit_balance_usd + ?, updated_at = NOW() WHERE id = ? AND deleted_at IS NULL`, creditUSD, userID)
		if up.Error != nil {
			return up.Error
		}
		if up.RowsAffected == 0 {
			return domain.ErrUserNotFound
		}
		credited = true
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("add stripe payment: %w", err)
	}
	return credited, nil
}
