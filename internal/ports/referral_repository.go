package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// ReferralRepository manages referral codes, attribution, the signup bonus
// and referrer earnings. Commission crediting itself happens atomically with
// usage recording (see UsageRepository.Record).
type ReferralRepository interface {
	// EnsureCode returns the user's referral code, creating it if needed.
	EnsureCode(ctx context.Context, userID int64) (string, error)
	// Attach records code's owner as userID's referrer. It is a no-op
	// (attached=false) for unknown codes, self-referrals or users who
	// already have a referrer. On success the referred user is credited
	// bonusUSD in the same statement, so the bonus is granted at most once.
	Attach(ctx context.Context, userID int64, code string, bonusUSD float64) (attached bool, err error)
	// GrantSignupBonus credits amountUSD once per user (granted=false on repeat).
	GrantSignupBonus(ctx context.Context, userID int64, amountUSD float64) (granted bool, err error)
	// Stats returns the referrer's counts and per-model earnings.
	Stats(ctx context.Context, userID int64) (*domain.ReferralStats, error)
}
