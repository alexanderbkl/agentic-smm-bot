package ports

import "context"

// StripePaymentRepository records completed Stripe Checkout payments and
// credits the buyer. It is intentionally separate from AccountRepository so
// adding card billing does not widen the interface that every existing
// fake in the test suite has to implement.
type StripePaymentRepository interface {
	// AddStripePayment records a completed Checkout Session and adds
	// creditUSD to the user's balance, atomically and idempotently: a
	// repeated session id is a no-op that reports credited=false.
	AddStripePayment(ctx context.Context, userID int64, sessionID string, amountCents int64, currency string, creditUSD float64) (credited bool, err error)
}
