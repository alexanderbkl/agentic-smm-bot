package postgres

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"gorm.io/gorm"
)

// ReferralRepository implements ports.ReferralRepository with plain SQL
// (the referral columns are outside the gorm/gen user model).
type ReferralRepository struct {
	db *gorm.DB
}

func NewReferralRepository(db *gorm.DB) *ReferralRepository {
	return &ReferralRepository{db: db}
}

func newReferralCode() (string, error) {
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)), nil
}

func (r *ReferralRepository) EnsureCode(ctx context.Context, userID int64) (string, error) {
	get := func() (string, error) {
		var codes []string
		err := r.db.WithContext(ctx).Raw(`SELECT COALESCE(referral_code, '') FROM users WHERE id = ? AND deleted_at IS NULL`, userID).Scan(&codes).Error
		if err != nil {
			return "", fmt.Errorf("load referral code: %w", err)
		}
		if len(codes) == 0 {
			return "", domain.ErrUserNotFound
		}
		return codes[0], nil
	}
	code, err := get()
	if err != nil || code != "" {
		return code, err
	}
	// Retry on the (unlikely) unique-index collision.
	for i := 0; i < 5; i++ {
		candidate, err := newReferralCode()
		if err != nil {
			return "", err
		}
		if err := r.db.WithContext(ctx).Exec(
			`UPDATE users SET referral_code = ? WHERE id = ? AND referral_code IS NULL`, candidate, userID,
		).Error; err != nil {
			continue
		}
		return get()
	}
	return "", fmt.Errorf("generate referral code: too many collisions")
}

func (r *ReferralRepository) Attach(ctx context.Context, userID int64, code string, bonusUSD float64) (bool, error) {
	res := r.db.WithContext(ctx).Exec(`
		UPDATE users SET referred_by_user_id = ref.id, credit_balance_usd = credit_balance_usd + ?
		FROM (SELECT id FROM users WHERE referral_code = ? AND deleted_at IS NULL) ref
		WHERE users.id = ? AND users.referred_by_user_id IS NULL AND ref.id <> users.id`,
		bonusUSD, strings.ToLower(code), userID)
	if res.Error != nil {
		return false, fmt.Errorf("attach referrer: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

func (r *ReferralRepository) GrantSignupBonus(ctx context.Context, userID int64, amountUSD float64) (bool, error) {
	res := r.db.WithContext(ctx).Exec(`
		UPDATE users SET credit_balance_usd = credit_balance_usd + ?, signup_bonus_granted = TRUE
		WHERE id = ? AND NOT signup_bonus_granted`, amountUSD, userID)
	if res.Error != nil {
		return false, fmt.Errorf("grant signup bonus: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

func (r *ReferralRepository) Stats(ctx context.Context, userID int64) (*domain.ReferralStats, error) {
	code, err := r.EnsureCode(ctx, userID)
	if err != nil {
		return nil, err
	}
	stats := &domain.ReferralStats{Code: code}
	if err := r.db.WithContext(ctx).Raw(
		`SELECT COUNT(*) FROM users WHERE referred_by_user_id = ? AND deleted_at IS NULL`, userID,
	).Scan(&stats.ReferredCount).Error; err != nil {
		return nil, fmt.Errorf("count referrals: %w", err)
	}
	var rows []struct {
		Kind      string
		Provider  string
		EarnedUSD float64
	}
	if err := r.db.WithContext(ctx).Raw(`
		SELECT kind, provider, SUM(amount_usd)::float8 AS earned_usd
		FROM referral_earnings WHERE referrer_user_id = ? GROUP BY kind, provider`, userID,
	).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("referral earnings: %w", err)
	}
	for _, row := range rows {
		stats.TotalUSD += row.EarnedUSD
		stats.ByModel = append(stats.ByModel, domain.ReferralModelEarning{Kind: row.Kind, Provider: row.Provider, EarnedUSD: row.EarnedUSD})
	}
	return stats, nil
}
