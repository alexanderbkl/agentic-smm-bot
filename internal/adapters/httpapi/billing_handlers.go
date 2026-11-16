package httpapi

import (
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
)

// maxWebhookBytes bounds the Stripe webhook body we are willing to read.
const maxWebhookBytes = 1 << 20 // 1 MiB

type checkoutRequest struct {
	AmountUSD float64 `json:"amount_usd"`
}

type checkoutResponse struct {
	URL string `json:"url"`
}

// handleCreateCheckout starts a card top-up for the authenticated user and
// returns the Stripe-hosted checkout URL.
func (s *Server) handleCreateCheckout(w http.ResponseWriter, r *http.Request, userID int64) {
	if s.billing == nil {
		writeError(w, http.StatusServiceUnavailable, "card checkout is not configured")
		return
	}
	var req checkoutRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	url, err := s.billing.CreateCheckout(r.Context(), userID, req.AmountUSD)
	if err != nil {
		if errors.Is(err, application.ErrInvalidTopUpAmount) {
			writeError(w, http.StatusBadRequest, "amount must be between $5 and $100")
			return
		}
		log.Printf("httpapi: create checkout for user %d: %v", userID, err)
		writeError(w, http.StatusBadGateway, "could not start checkout")
		return
	}
	writeJSON(w, http.StatusOK, checkoutResponse{URL: url})
}

// handleStripeWebhook receives Stripe events. It is intentionally
// unauthenticated (Stripe cannot present a bearer token); authenticity comes
// from the Stripe-Signature HMAC verified in the use case. The raw body must
// be read untouched.
func (s *Server) handleStripeWebhook(w http.ResponseWriter, r *http.Request) {
	if s.billing == nil {
		writeError(w, http.StatusServiceUnavailable, "billing is not configured")
		return
	}
	payload, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read body")
		return
	}
	userID, err := s.billing.HandleWebhook(r.Context(), payload, r.Header.Get("Stripe-Signature"))
	if err != nil {
		log.Printf("httpapi: stripe webhook: %v", err)
		writeError(w, http.StatusBadRequest, "invalid webhook")
		return
	}
	if userID > 0 {
		log.Printf("httpapi: stripe webhook credited user %d", userID)
	}
	writeJSON(w, http.StatusOK, map[string]string{"received": "true"})
}
