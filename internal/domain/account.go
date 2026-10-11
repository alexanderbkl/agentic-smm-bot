package domain

import (
	"errors"
	"fmt"
)

const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

// ErrInsufficientCredit is matched (errors.Is) by InsufficientCreditError.
var ErrInsufficientCredit = errors.New("insufficient credit")

// InsufficientCreditError reports that a user's remaining credit does not
// cover the (estimated) cost of a generation.
type InsufficientCreditError struct {
	BalanceUSD  float64
	RequiredUSD float64
}

func (e *InsufficientCreditError) Error() string {
	return fmt.Sprintf("insufficient credit: balance $%.4f, required ~$%.4f", e.BalanceUSD, e.RequiredUSD)
}

func (e *InsufficientCreditError) Is(target error) bool { return target == ErrInsufficientCredit }

// Account is a user's role and remaining credit.
type Account struct {
	UserID           int64
	Role             string
	CreditBalanceUSD float64
	// Timezone is the user's IANA timezone name; empty when not set.
	Timezone string
}

// AdminUserRow is one entry of the admin user list.
type AdminUserRow struct {
	UserID           int64
	TelegramID       int64
	Username         string
	FirstName        string
	Role             string
	CreditBalanceUSD float64
	SpentUSD         float64
}
