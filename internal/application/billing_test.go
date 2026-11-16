package application

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"

	stripeadapter "github.com/alexanderbkl/agentic-smm-bot/internal/adapters/stripe"
)

type fakeStripeRepo struct {
	credited  bool
	calls     int
	lastUser  int64
	lastAmt   int64
	lastCur   string
	lastUSA   float64
	lastSess  string
}

func (f *fakeStripeRepo) AddStripePayment(_ context.Context, userID int64, sessionID string, amountCents int64, currency string, creditUSD float64) (bool, error) {
	f.calls++
	f.lastUser, f.lastSess, f.lastAmt, f.lastCur, f.lastUSA = userID, sessionID, amountCents, currency, creditUSD
	return f.credited, nil
}

func signPayload(secret string, payload []byte) string {
	ts := time.Now().Unix()
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.", ts)
	mac.Write(payload)
	return fmt.Sprintf("t=%d,v1=%s", ts, hex.EncodeToString(mac.Sum(nil)))
}

func newTestBilling(repo *fakeStripeRepo, secret string) *Billing {
	return NewBilling(repo, stripeadapter.NewClient("sk_test_x", secret), "https://example.test", "usd")
}

func TestHandleWebhookCreditsPaidSession(t *testing.T) {
	const secret = "whsec_test"
	repo := &fakeStripeRepo{credited: true}
	b := newTestBilling(repo, secret)

	payload := []byte(`{"id":"evt_1","type":"checkout.session.completed","data":{"object":{"id":"cs_test_1","amount_total":2500,"currency":"usd","payment_status":"paid","metadata":{"user_id":"42"}}}}`)
	userID, err := b.HandleWebhook(context.Background(), payload, signPayload(secret, payload))
	if err != nil {
		t.Fatalf("HandleWebhook: %v", err)
	}
	if userID != 42 {
		t.Fatalf("userID = %d, want 42", userID)
	}
	if repo.calls != 1 || repo.lastAmt != 2500 || repo.lastUSA != 25 || repo.lastCur != "usd" || repo.lastSess != "cs_test_1" {
		t.Fatalf("unexpected repo call: %+v", repo)
	}
}

func TestHandleWebhookIgnoresUnpaidAndOtherEvents(t *testing.T) {
	const secret = "whsec_test"
	repo := &fakeStripeRepo{credited: true}
	b := newTestBilling(repo, secret)

	cases := []string{
		`{"type":"checkout.session.completed","data":{"object":{"id":"cs_1","amount_total":1000,"currency":"usd","payment_status":"unpaid","metadata":{"user_id":"7"}}}}`,
		`{"type":"customer.created","data":{"object":{"id":"cus_1"}}}`,
	}
	for _, p := range cases {
		payload := []byte(p)
		if _, err := b.HandleWebhook(context.Background(), payload, signPayload(secret, payload)); err != nil {
			t.Fatalf("HandleWebhook(%s): %v", p, err)
		}
	}
	if repo.calls != 0 {
		t.Fatalf("repo called %d times, want 0", repo.calls)
	}
}

func TestHandleWebhookRejectsBadSignature(t *testing.T) {
	repo := &fakeStripeRepo{credited: true}
	b := newTestBilling(repo, "whsec_test")
	payload := []byte(`{"type":"checkout.session.completed"}`)
	if _, err := b.HandleWebhook(context.Background(), payload, "t=1,v1=deadbeef"); err == nil {
		t.Fatal("expected signature error, got nil")
	}
	if repo.calls != 0 {
		t.Fatal("repo must not be called on bad signature")
	}
}

func TestCreateCheckoutBounds(t *testing.T) {
	b := newTestBilling(&fakeStripeRepo{}, "whsec_test")
	for _, amt := range []float64{0, 4.99, 100.01, -10} {
		if _, err := b.CreateCheckout(context.Background(), 1, amt); err == nil {
			t.Fatalf("amount %v: expected error", amt)
		}
	}
}
