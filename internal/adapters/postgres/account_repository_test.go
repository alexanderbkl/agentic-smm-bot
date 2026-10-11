package postgres

import "testing"

func TestLikePattern(t *testing.T) {
	for in, want := range map[string]string{
		"Jo":      "jo%",
		"*smith":  "%smith",
		"j*n":     "j%n",
		"*bob*":   "%bob%",
		"50%_off": `50\%\_off%`,
	} {
		if got := likePattern(in); got != want {
			t.Errorf("likePattern(%q) = %q, want %q", in, got, want)
		}
	}
}
