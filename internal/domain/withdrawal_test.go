package domain

import "testing"

func TestValidateWithdrawalField(t *testing.T) {
	ok := map[[2]string]string{
		{FieldEmail, " A@b.com "}:                  "a@b.com",
		{FieldIBAN, "gb82 WEST 1234 5698 7654 32"}: "GB82WEST12345698765432",
		{FieldBIC, "deutdeff"}:                     "DEUTDEFF",
		{FieldPhone, "+34 600-111-222"}:            "+34600111222",
		{FieldCurrency, "USDC"}:                    "usdc",
	}
	for in, want := range ok {
		if got, err := ValidateWithdrawalField(in[0], in[1]); err != nil || got != want {
			t.Errorf("%v = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := [][2]string{{FieldEmail, "x"}, {FieldEmail, "N <a@b.com>"}, {FieldIBAN, "GB82WEST12345698765433"}, {FieldBIC, "abc"}, {FieldPhone, "12"}, {FieldCurrency, "doge"}, {FieldName, "a"}}
	for _, in := range bad {
		if _, err := ValidateWithdrawalField(in[0], in[1]); err == nil {
			t.Errorf("%v should be invalid", in)
		}
	}
}

func TestCheckWithdrawalAmount(t *testing.T) {
	b := ReferralBalance{BalanceUSD: 30, ReservedUSD: 15}
	if err := CheckWithdrawalAmount(9.99, b); err != ErrWithdrawalBelowMinimum {
		t.Errorf("got %v", err)
	}
	if err := CheckWithdrawalAmount(15.01, b); err != ErrInsufficientReferralBal {
		t.Errorf("got %v", err)
	}
	if err := CheckWithdrawalAmount(15, b); err != nil {
		t.Errorf("got %v", err)
	}
}

func TestValidCryptoChain(t *testing.T) {
	if c, ok := ValidCryptoChain("usdc", "tron"); !ok || c != "TRON" {
		t.Errorf("got %q %v", c, ok)
	}
	if _, ok := ValidCryptoChain("btc", "Ethereum"); ok {
		t.Error("btc on Ethereum must be invalid")
	}
}
