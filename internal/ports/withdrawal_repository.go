package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// WithdrawalRepository stores cash withdrawal tickets and moves referral
// balance. Every method that touches money is atomic.
type WithdrawalRepository interface {
	// Balance returns the user's referral balance and the amount reserved
	// by their open requests.
	Balance(ctx context.Context, userID int64) (*domain.ReferralBalance, error)
	// Create opens a pending request after verifying, under a row lock,
	// the minimum and the available (unreserved) balance. It returns
	// domain.ErrWithdrawalBelowMinimum or domain.ErrInsufficientReferralBal.
	Create(ctx context.Context, userID int64, method string, amountUSD float64, details map[string]string) (*domain.WithdrawalRequest, error)
	// Redeem moves amountUSD from the available referral balance to the
	// user's bot credit. Same errors as Create.
	Redeem(ctx context.Context, userID int64, amountUSD float64) error
	// Get returns the request or domain.ErrWithdrawalNotFound.
	Get(ctx context.Context, id int64) (*domain.WithdrawalRequest, error)
	// ListByUser returns the user's most recent requests, newest first.
	ListByUser(ctx context.Context, userID int64, limit int) ([]domain.WithdrawalRequest, error)
	// List returns one page of requests with the given status (oldest
	// first) plus the total.
	List(ctx context.Context, status string, limit, offset int) ([]domain.WithdrawalRequest, int64, error)
	// Messages returns the request's conversation, oldest first.
	Messages(ctx context.Context, id int64) ([]domain.WithdrawalMessage, error)
	// RequestInfo moves an open request to info_requested and records the
	// admin's question.
	RequestInfo(ctx context.Context, id int64, message string) error
	// UserReply records the user's answer and returns the request to
	// pending. Only the owner of an info_requested request may reply.
	UserReply(ctx context.Context, id, userID int64, message string) error
	// Reject discards an open request; reason may be empty.
	Reject(ctx context.Context, id int64, reason string) error
	// Cancel lets the owner withdraw their own open request.
	Cancel(ctx context.Context, id, userID int64) error
	// Complete marks an open request paid and deducts its amount from the
	// requester's referral balance. Returns domain.ErrInsufficientReferralBal
	// if the balance no longer covers it.
	Complete(ctx context.Context, id int64) error
}
