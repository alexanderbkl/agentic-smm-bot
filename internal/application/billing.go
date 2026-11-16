package application

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"

	stripeadapter "github.com/alexanderbkl/agentic-smm-bot/internal/adapters/stripe"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// Card top-up bounds, mirroring the Telegram Stars rules in stars.go and
// web/src/lib/credits.ts (min $5, max $100).
const (
	minCardTopUpUSD = 5.0
	maxCardTopUpUSD = 100.0
)

// ErrInvalidTopUpAmount is returned when a requested card top-up is outside
// the allowed range.
var ErrInvalidTopUpAmount = errors.New("invalid top-up amount")

// Billing owns the card-checkout flow: it creates Stripe Checkout Sessions
// for authenticated web users and turns verified webhooks back into
// credits. It is the card counterpart of BotUseCase's Telegram Stars flow.
type Billing struct {
	repo       ports.StripePaymentRepository
	stripe     *stripeadapter.Client
	webBaseURL string
	currency   string
}

// NewBilling wires the billing use case. webBaseURL is the public site root
// (e.g. https://autosmm.app) used to build the post-checkout redirect URLs.
func NewBilling(repo ports.StripePaymentRepository, client *stripeadapter.Client, webBaseURL, currency string) *Billing {
	if currency == "" {
		currency = "usd"
	}
	if webBaseURL == "" {
		webBaseURL = "https://autosmm.app"
	}
	return &Billing{repo: repo, stripe: client, webBaseURL: webBaseURL, currency: currency}
}

// CreateCheckout starts a card top-up for userID and returns the Stripe-
// hosted checkout URL the browser should be redirected to.
func (b *Billing) CreateCheckout(ctx context.Context, userID int64, amountUSD float64) (string, error) {
	if math.IsNaN(amountUSD) || math.IsInf(amountUSD, 0) || amountUSD < minCardTopUpUSD || amountUSD > maxCardTopUpUSD {
		return "", ErrInvalidTopUpAmount
	}
	cents := int64(math.Round(amountUSD * 100))
	session, err := b.stripe.CreateCheckoutSession(ctx, stripeadapter.CheckoutParams{
		AmountCents:       cents,
		Currency:          b.currency,
		ProductName:       fmt.Sprintf("$%.0f generation credit", amountUSD),
		Description:       fmt.Sprintf("Adds $%.0f USD of generation credit to your autosmm.app account.", amountUSD),
		SuccessURL:        b.webBaseURL + "/credits?checkout=success",
		CancelURL:         b.webBaseURL + "/credits?checkout=cancelled",
		ClientReferenceID: strconv.FormatInt(userID, 10),
		Metadata:          map[string]string{"user_id": strconv.FormatInt(userID, 10)},
	})
	if err != nil {
		return "", err
	}
	return session.URL, nil
}

// HandleWebhook verifies a Stripe webhook payload and credits the buyer on
// checkout.session.completed. Unknown event types are ignored. It returns
// the credited user id (0 when nothing was credited).
func (b *Billing) HandleWebhook(ctx context.Context, payload []byte, sigHeader string) (int64, error) {
	event, err := b.stripe.VerifyWebhook(payload, sigHeader)
	if err != nil {
		return 0, err
	}
	if event.Type != "checkout.session.completed" && event.Type != "checkout.session.async_payment_succeeded" {
		return 0, nil
	}
	session := event.Data.Object
	if session.PaymentStatus != "" && session.PaymentStatus != "paid" {
		return 0, nil
	}
	userID, err := strconv.ParseInt(session.Metadata["user_id"], 10, 64)
	if err != nil || userID <= 0 {
		// Fall back to client_reference_id, which we also set.
		if userID, err = strconv.ParseInt(session.Metadata["client_reference_id"], 10, 64); err != nil {
			return 0, fmt.Errorf("billing: session %s has no user id", session.ID)
		}
	}
	if userID <= 0 {
		return 0, fmt.Errorf("billing: session %s has invalid user id", session.ID)
	}

	creditUSD := float64(session.AmountTotal) / 100
	credited, err := b.repo.AddStripePayment(ctx, userID, session.ID, session.AmountTotal, session.Currency, creditUSD)
	if err != nil {
		return 0, err
	}
	if !credited {
		return userID, nil
	}
	return userID, nil
}
