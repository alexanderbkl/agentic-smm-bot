package application

import "testing"

func TestStarsForUSD(t *testing.T) {
	for usd, want := range map[float64]int{5: 425, 10: 850, 20: 1700, 7.5: 638} {
		if got := starsForUSD(usd); got != want {
			t.Errorf("starsForUSD(%v)=%d want %d", usd, got, want)
		}
	}
}

func TestValidateStarsPayment(t *testing.T) {
	payload := starsPayload(7, 10)
	if usd, ok := validateStarsPayment(7, starsCurrency, 850, payload); !ok || usd != 10 {
		t.Fatalf("valid payment rejected: %v %v", usd, ok)
	}
	bad := []struct {
		uid     int64
		cur     string
		total   int
		payload string
	}{
		{8, starsCurrency, 850, payload},
		{7, "USD", 850, payload},
		{7, starsCurrency, 1, payload},
		{7, starsCurrency, 850, "stars:7:100"},
		{7, starsCurrency, 850, "junk"},
	}
	for i, b := range bad {
		if _, ok := validateStarsPayment(b.uid, b.cur, b.total, b.payload); ok {
			t.Errorf("case %d should be rejected", i)
		}
	}
}
