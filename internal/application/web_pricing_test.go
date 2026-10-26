package application

import (
	"context"
	"errors"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

type fakePricing map[string]float64

func (f fakePricing) Markups(context.Context) (map[string]float64, error) { return f, nil }
func (f fakePricing) SetMarkup(context.Context, string, string, float64) error {
	return nil
}

func TestPricingMatrixAppliesMarkupAndDuration(t *testing.T) {
	w := &WebUseCase{
		llms:           map[string]ports.LLMProvider{ports.LLMProviderOpenAI: nil, ports.LLMProviderGemini: nil},
		videoProviders: map[string]ports.VideoProvider{ports.VideoProviderWan25: nil, ports.VideoProviderXAI: nil},
		pricing:        fakePricing{"video:xai": 100},
	}
	m := w.PricingMatrix(context.Background())
	if len(m.Text) != 2 || len(m.Video) != 2 || len(m.Image) != 0 {
		t.Fatalf("unexpected matrix: %+v", m)
	}
	for _, v := range m.Video {
		if v.Provider != ports.VideoProviderXAI {
			continue
		}
		want := (5*xaiVideoPricePerSecondUSD + xaiVideoPerInputImageUSD) * 2
		if diff := v.EstimatedCostUSD - want; diff > 1e-9 || diff < -1e-9 {
			t.Fatalf("xai estimate = %v, want %v", v.EstimatedCostUSD, want)
		}
	}
}

func TestNormalizeVideoDuration(t *testing.T) {
	if d, err := normalizeVideoDuration(0); err != nil || d != ports.MinVideoDurationSeconds {
		t.Fatalf("default: %d %v", d, err)
	}
	if d, err := normalizeVideoDuration(15); err != nil || d != 15 {
		t.Fatalf("15: %d %v", d, err)
	}
	for _, bad := range []int{3, 7, 35, -5} {
		if _, err := normalizeVideoDuration(bad); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("%d: expected ErrInvalidInput, got %v", bad, err)
		}
	}
}

func TestResolveLLMRejectsUnknownModel(t *testing.T) {
	w := &WebUseCase{llms: map[string]ports.LLMProvider{}}
	if _, _, err := w.resolveLLM("bogus"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
}
