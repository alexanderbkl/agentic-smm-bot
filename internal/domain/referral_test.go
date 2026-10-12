package domain

import (
	"math"
	"testing"
)

func TestReferralCommission(t *testing.T) {
	cost := 0.14
	billed := ApplyMarkup(cost, 30)
	if got, want := ReferralCommission(cost, billed), 0.14*0.30/2; math.Abs(got-want) > 1e-9 {
		t.Errorf("commission = %v, want %v", got, want)
	}
	if ReferralCommission(cost, cost) != 0 {
		t.Error("no markup must yield no commission")
	}
}

func TestParseReferralPayload(t *testing.T) {
	for in, want := range map[string]string{"ref_abc123": "abc123", " ref_x ": "x", "": "", "foo": "", "ref_": ""} {
		if got := ParseReferralPayload(in); got != want {
			t.Errorf("ParseReferralPayload(%q) = %q, want %q", in, got, want)
		}
	}
}
