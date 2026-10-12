package domain

import "strings"

const (
	// ReferralShare is the fraction of the admin markup (the extra charged
	// on top of provider cost) credited to the referrer.
	ReferralShare = 0.5
	// SignupBonusUSD is the free credit every new user receives once.
	SignupBonusUSD = 1.0
	// ReferredBonusUSD is the extra free credit a new user receives, on top
	// of SignupBonusUSD, when joining through a referral deeplink.
	ReferredBonusUSD = 1.0
	// ReferralStartPrefix prefixes the deeplink payload: /start ref_<code>.
	ReferralStartPrefix = "ref_"
)

// ReferralCommission returns the referrer's cut of a charge, given the
// provider cost and the amount billed to the user.
func ReferralCommission(cost, billed float64) float64 {
	if billed <= cost {
		return 0
	}
	return (billed - cost) * ReferralShare
}

// ParseReferralPayload extracts the code from a "/start" payload, or "".
func ParseReferralPayload(payload string) string {
	code, ok := strings.CutPrefix(strings.TrimSpace(payload), ReferralStartPrefix)
	if !ok || len(code) > 32 {
		return ""
	}
	return code
}

// ReferralModelEarning is the referrer's earnings for one model.
type ReferralModelEarning struct {
	Kind      string
	Provider  string
	EarnedUSD float64
}

// ReferralStats summarises a referrer's program.
type ReferralStats struct {
	Code          string
	ReferredCount int64
	TotalUSD      float64
	ByModel       []ReferralModelEarning
}
