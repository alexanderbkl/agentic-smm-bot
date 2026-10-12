package domain

import (
	"errors"
	"math"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Payout methods.
const (
	WithdrawMethodPayPal = "paypal"
	WithdrawMethodBank   = "bank"
	WithdrawMethodCrypto = "crypto"
	WithdrawMethodBizum  = "bizum"
)

// Withdrawal request lifecycle. Open requests (pending, info_requested)
// reserve part of the referral balance; the balance is only deducted when
// an admin marks the request completed.
const (
	WithdrawalStatusPending       = "pending"
	WithdrawalStatusInfoRequested = "info_requested"
	WithdrawalStatusCompleted     = "completed"
	WithdrawalStatusRejected      = "rejected"
	WithdrawalStatusCancelled     = "cancelled"
)

// MinWithdrawalUSD is the smallest cash withdrawal (and credit redemption).
const MinWithdrawalUSD = 10.0

// Withdrawal message authors.
const (
	WithdrawalAuthorAdmin = "admin"
	WithdrawalAuthorUser  = "user"
)

// Detail field keys stored in WithdrawalRequest.Details.
const (
	FieldEmail    = "email"
	FieldName     = "name"
	FieldIBAN     = "iban"
	FieldBIC      = "bic"
	FieldCurrency = "currency"
	FieldChain    = "chain"
	FieldAddress  = "address"
	FieldPhone    = "phone"
)

var (
	ErrWithdrawalNotFound       = errors.New("withdrawal request not found")
	ErrWithdrawalInvalidState   = errors.New("withdrawal request is not in a state that allows this action")
	ErrWithdrawalBelowMinimum   = errors.New("amount is below the minimum withdrawal")
	ErrInsufficientReferralBal  = errors.New("insufficient referral balance")
	ErrInvalidWithdrawalDetails = errors.New("invalid withdrawal details")
)

// WithdrawalMethods lists the payout methods in display order.
var WithdrawalMethods = []string{WithdrawMethodPayPal, WithdrawMethodBank, WithdrawMethodCrypto, WithdrawMethodBizum}

// WithdrawalFields returns the ordered detail fields a method requires.
// For crypto the user chooses currency and chain from fixed options.
func WithdrawalFields(method string) []string {
	switch method {
	case WithdrawMethodPayPal:
		return []string{FieldEmail}
	case WithdrawMethodBank:
		return []string{FieldName, FieldIBAN, FieldBIC}
	case WithdrawMethodCrypto:
		return []string{FieldCurrency, FieldChain, FieldAddress}
	case WithdrawMethodBizum:
		return []string{FieldPhone, FieldName}
	}
	return nil
}

// ValidWithdrawalMethod reports whether m is a supported payout method.
func ValidWithdrawalMethod(m string) bool { return WithdrawalFields(m) != nil }

// CryptoChains maps each supported currency to the chains it can be sent on.
var CryptoChains = map[string][]string{
	"btc":  {"Bitcoin"},
	"eth":  {"Ethereum", "Arbitrum", "Base", "Optimism"},
	"usdc": {"Ethereum", "Polygon", "Solana", "Base", "Arbitrum", "TRON"},
	"trx":  {"TRON"},
	"ton":  {"TON"},
}

// CryptoCurrencies lists the supported currencies in display order.
var CryptoCurrencies = []string{"btc", "eth", "usdc", "trx", "ton"}

var (
	ibanRe    = regexp.MustCompile(`^[A-Z]{2}[0-9]{2}[A-Z0-9]{11,30}$`)
	bicRe     = regexp.MustCompile(`^[A-Z]{4}[A-Z]{2}[A-Z0-9]{2}([A-Z0-9]{3})?$`)
	phoneRe   = regexp.MustCompile(`^\+?[0-9]{9,15}$`)
	addressRe = regexp.MustCompile(`^[A-Za-z0-9:_\-]{20,128}$`)
)

// ValidateWithdrawalField validates and normalises one detail value.
func ValidateWithdrawalField(key, value string) (string, error) {
	v := strings.TrimSpace(value)
	bad := ErrInvalidWithdrawalDetails
	switch key {
	case FieldEmail:
		addr, err := mail.ParseAddress(v)
		if err != nil || addr.Address != v || len(v) > 254 {
			return "", bad
		}
		return strings.ToLower(v), nil
	case FieldName:
		if n := utf8.RuneCountInString(v); n < 2 || n > 100 {
			return "", bad
		}
		return v, nil
	case FieldIBAN:
		v = strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(v))
		if !ibanRe.MatchString(v) || !ibanChecksum(v) {
			return "", bad
		}
		return v, nil
	case FieldBIC:
		v = strings.ToUpper(strings.ReplaceAll(v, " ", ""))
		if !bicRe.MatchString(v) {
			return "", bad
		}
		return v, nil
	case FieldPhone:
		v = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "").Replace(v)
		if !phoneRe.MatchString(v) {
			return "", bad
		}
		return v, nil
	case FieldCurrency:
		v = strings.ToLower(v)
		if _, ok := CryptoChains[v]; !ok {
			return "", bad
		}
		return v, nil
	case FieldAddress:
		if !addressRe.MatchString(v) {
			return "", bad
		}
		return v, nil
	}
	return "", bad
}

// ValidCryptoChain reports whether chain is supported for currency
// (case-insensitive) and returns its canonical spelling.
func ValidCryptoChain(currency, chain string) (string, bool) {
	for _, c := range CryptoChains[strings.ToLower(currency)] {
		if strings.EqualFold(c, strings.TrimSpace(chain)) {
			return c, true
		}
	}
	return "", false
}

// ibanChecksum implements the ISO 7064 mod-97 check.
func ibanChecksum(iban string) bool {
	s := iban[4:] + iban[:4]
	rem := 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			rem = (rem*10 + int(r-'0')) % 97
		case r >= 'A' && r <= 'Z':
			rem = (rem*100 + int(r-'A') + 10) % 97
		default:
			return false
		}
	}
	return rem == 1
}

// RoundCents rounds a USD amount to cents.
func RoundCents(usd float64) float64 { return math.Round(usd*100) / 100 }

// ReferralBalance is a user's referral earnings split into the part held by
// open withdrawal requests and the rest.
type ReferralBalance struct {
	BalanceUSD  float64
	ReservedUSD float64
}

// AvailableUSD is what can still be withdrawn or redeemed.
func (b ReferralBalance) AvailableUSD() float64 {
	a := b.BalanceUSD - b.ReservedUSD
	if a < 0 {
		return 0
	}
	return a
}

// CheckWithdrawalAmount verifies amount against the minimum and balance.
func CheckWithdrawalAmount(amount float64, b ReferralBalance) error {
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount < MinWithdrawalUSD {
		return ErrWithdrawalBelowMinimum
	}
	if amount > b.AvailableUSD()+1e-9 {
		return ErrInsufficientReferralBal
	}
	return nil
}

// WithdrawalRequest is one cash withdrawal ticket.
type WithdrawalRequest struct {
	ID         int64
	UserID     int64
	TelegramID int64
	Username   string
	FirstName  string
	Method     string
	AmountUSD  float64
	Details    map[string]string
	Status     string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// IsOpen reports whether the request still awaits resolution.
func (r WithdrawalRequest) IsOpen() bool {
	return r.Status == WithdrawalStatusPending || r.Status == WithdrawalStatusInfoRequested
}

// WithdrawalMessage is one entry of a request's conversation.
type WithdrawalMessage struct {
	Author    string
	Body      string
	CreatedAt time.Time
}

// ValidWithdrawalStatus reports whether s is a known status.
func ValidWithdrawalStatus(s string) bool {
	switch s {
	case WithdrawalStatusPending, WithdrawalStatusInfoRequested, WithdrawalStatusCompleted,
		WithdrawalStatusRejected, WithdrawalStatusCancelled:
		return true
	}
	return false
}
