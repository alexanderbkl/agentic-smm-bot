// Package stripe is a minimal Stripe API adapter: it creates Checkout
// Sessions over Stripe's REST API and verifies webhook signatures. It
// deliberately depends only on the standard library so the service keeps
// its small dependency surface (see go.mod) and works offline apart from
// the single outbound HTTPS call.
package stripe

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// defaultBaseURL is Stripe's live/test REST root. Separate so tests can
// point the client at an httptest server.
const defaultBaseURL = "https://api.stripe.com"

// webhookTolerance is how far the webhook timestamp may drift from now.
// Mirrors Stripe's own recommended 5-minute window.
const webhookTolerance = 5 * time.Minute

// Client talks to the Stripe API with a secret key and verifies webhook
// payloads with the endpoint's signing secret.
type Client struct {
	secretKey     string
	webhookSecret string
	baseURL       string
	http          *http.Client
}

// NewClient returns a Client. webhookSecret may be empty, in which case
// VerifyWebhook always fails (the caller must not accept unverified
// events).
func NewClient(secretKey, webhookSecret string) *Client {
	return &Client{
		secretKey:     secretKey,
		webhookSecret: webhookSecret,
		baseURL:       defaultBaseURL,
		http:          &http.Client{Timeout: 20 * time.Second},
	}
}

// SetBaseURL overrides the API root (tests only).
func (c *Client) SetBaseURL(u string) { c.baseURL = u }

// CheckoutParams describes a one-off credit purchase.
type CheckoutParams struct {
	// AmountCents is the amount to charge, in the currency's minor unit.
	AmountCents int64
	// Currency is an ISO code such as "usd" or "eur".
	Currency string
	// ProductName is shown on the Stripe-hosted checkout page.
	ProductName string
	// Description is the optional line-item description.
	Description string
	// SuccessURL / CancelURL are where Stripe redirects the buyer.
	SuccessURL string
	CancelURL  string
	// ClientReferenceID is echoed back on the session (we use users.id).
	ClientReferenceID string
	// Metadata is copied into the session metadata.
	Metadata map[string]string
}

// Session is the subset of Stripe's Checkout Session we care about.
type Session struct {
	ID            string            `json:"id"`
	URL           string            `json:"url"`
	AmountTotal   int64             `json:"amount_total"`
	Currency      string            `json:"currency"`
	PaymentStatus string            `json:"payment_status"`
	Metadata      map[string]string `json:"metadata"`
}

// CreateCheckoutSession creates a hosted Checkout Session and returns it.
func (c *Client) CreateCheckoutSession(ctx context.Context, p CheckoutParams) (*Session, error) {
	if c.secretKey == "" {
		return nil, errors.New("stripe: secret key not configured")
	}
	if p.AmountCents <= 0 {
		return nil, errors.New("stripe: amount must be positive")
	}
	if p.Currency == "" {
		p.Currency = "usd"
	}

	form := url.Values{}
	form.Set("mode", "payment")
	form.Set("success_url", p.SuccessURL)
	form.Set("cancel_url", p.CancelURL)
	form.Set("client_reference_id", p.ClientReferenceID)
	form.Set("line_items[0][quantity]", "1")
	form.Set("line_items[0][price_data][currency]", p.Currency)
	form.Set("line_items[0][price_data][unit_amount]", strconv.FormatInt(p.AmountCents, 10))
	form.Set("line_items[0][price_data][product_data][name]", p.ProductName)
	if p.Description != "" {
		form.Set("line_items[0][price_data][product_data][description]", p.Description)
	}
	for k, v := range p.Metadata {
		form.Set("metadata["+k+"]", v)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/checkout/sessions", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(c.secretKey, "")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("stripe: create checkout session: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("stripe: create checkout session: status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var session Session
	if err := json.Unmarshal(body, &session); err != nil {
		return nil, fmt.Errorf("stripe: decode session: %w", err)
	}
	return &session, nil
}

// Event is the subset of a Stripe webhook event we act on.
type Event struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		Object Session `json:"object"`
	} `json:"data"`
}

// VerifyWebhook validates the Stripe-Signature header against payload and
// returns the parsed event. It fails closed if no webhook secret is
// configured.
func (c *Client) VerifyWebhook(payload []byte, sigHeader string) (*Event, error) {
	if c.webhookSecret == "" {
		return nil, errors.New("stripe: webhook secret not configured")
	}
	if err := verifySignature(payload, sigHeader, c.webhookSecret, time.Now()); err != nil {
		return nil, err
	}
	var ev Event
	if err := json.Unmarshal(payload, &ev); err != nil {
		return nil, fmt.Errorf("stripe: decode event: %w", err)
	}
	return &ev, nil
}

// verifySignature implements Stripe's t=...,v1=... HMAC-SHA256 scheme.
func verifySignature(payload []byte, header, secret string, now time.Time) error {
	var timestamp string
	var signatures []string
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		switch {
		case strings.HasPrefix(part, "t="):
			timestamp = strings.TrimPrefix(part, "t=")
		case strings.HasPrefix(part, "v1="):
			signatures = append(signatures, strings.TrimPrefix(part, "v1="))
		}
	}
	if timestamp == "" || len(signatures) == 0 {
		return errors.New("stripe: malformed signature header")
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return errors.New("stripe: malformed signature timestamp")
	}
	if delta := now.Sub(time.Unix(ts, 0)); delta > webhookTolerance || delta < -webhookTolerance {
		return errors.New("stripe: signature timestamp outside tolerance")
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(payload)
	expected := mac.Sum(nil)

	for _, sig := range signatures {
		got, err := hex.DecodeString(sig)
		if err != nil {
			continue
		}
		if hmac.Equal(expected, got) {
			return nil
		}
	}
	return errors.New("stripe: signature mismatch")
}

// Ensure bytes is used even if future refactors drop it; keeps imports
// honest for the form body.
var _ = bytes.MinRead
