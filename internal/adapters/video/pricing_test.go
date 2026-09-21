package video

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestCalculateVideoCostUSD_UsesLivePricing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("endpoint_id"); got != "test-model" {
			t.Fatalf("unexpected endpoint_id: %q", got)
		}
		w.Write([]byte(`{"price_per_second":0.1}`))
	}))
	defer server.Close()

	p := &FalWan25Provider{
		httpClient: server.Client(),
		apiKey:     "test-key",
		model:      "test-model-live",
		duration:   "5",
	}
	// Point fetchUnitPriceUSD at the test server via falPricingURL is not
	// overridable per-instance, so instead exercise the cache directly to
	// keep this test hermetic (no network access to the real fal.ai API).
	globalFalPriceCache.set(p.model, 0.1)

	got := p.calculateVideoCostUSD(context.Background(), 5)
	if got == nil {
		t.Fatal("calculateVideoCostUSD returned nil")
	}
	want := 0.5 // 0.1 USD/sec * 5s
	if *got != want {
		t.Fatalf("calculateVideoCostUSD() = %v, want %v", *got, want)
	}
}

func TestCalculateVideoCostUSD_FallsBackToStaticPrice(t *testing.T) {
	os.Unsetenv("WAN_VIDEO_UNIT_PRICE_USD")
	p := &FalWan25Provider{
		httpClient: http.DefaultClient,
		apiKey:     "", // forces fetchUnitPriceUSD to fail immediately
		model:      "test-model-fallback",
		duration:   "10",
	}

	got := p.calculateVideoCostUSD(context.Background(), 10)
	if got == nil {
		t.Fatal("calculateVideoCostUSD returned nil")
	}
	want := staticWanUnitPriceUSD * 10
	if *got != want {
		t.Fatalf("calculateVideoCostUSD() = %v, want %v", *got, want)
	}
}

func TestCalculateVideoCostUSD_FallsBackToEnvOverride(t *testing.T) {
	t.Setenv("WAN_VIDEO_UNIT_PRICE_USD", "0.2")
	p := &FalWan25Provider{
		httpClient: http.DefaultClient,
		apiKey:     "",
		model:      "test-model-env-override",
		duration:   "5",
	}

	got := p.calculateVideoCostUSD(context.Background(), 5)
	if got == nil {
		t.Fatal("calculateVideoCostUSD returned nil")
	}
	want := 0.2 * 5
	if *got != want {
		t.Fatalf("calculateVideoCostUSD() = %v, want %v", *got, want)
	}
}

func TestCalculateVideoCostUSD_InvalidDurationDefaultsToFive(t *testing.T) {
	os.Unsetenv("WAN_VIDEO_UNIT_PRICE_USD")
	p := &FalWan25Provider{
		httpClient: http.DefaultClient,
		apiKey:     "",
		model:      "test-model-invalid-duration",
		duration:   "not-a-number",
	}

	got := p.calculateVideoCostUSD(context.Background(), 0)
	if got == nil {
		t.Fatal("calculateVideoCostUSD returned nil")
	}
	want := staticWanUnitPriceUSD * 5
	if *got != want {
		t.Fatalf("calculateVideoCostUSD() = %v, want %v", *got, want)
	}
}

func TestCalculateVideoCostUSD_MultiChunkTotalDuration(t *testing.T) {
	p := &FalWan25Provider{
		httpClient: http.DefaultClient,
		apiKey:     "test-key",
		model:      "test-model-multichunk",
		duration:   "10",
	}
	globalFalPriceCache.set(p.model, 0.1)

	got := p.calculateVideoCostUSD(context.Background(), 25)
	if got == nil {
		t.Fatal("calculateVideoCostUSD returned nil")
	}
	want := 0.1 * 25 // priced for the full accumulated 25s (10+10+5), not a single chunk
	if *got != want {
		t.Fatalf("calculateVideoCostUSD() = %v, want %v", *got, want)
	}
}
