package ports

import "context"

// PricingRepository stores the per-model markup percentage the admin adds
// on top of provider costs. Keys are "<kind>:<provider>" (see
// domain.UsageKind* and the provider name constants).
type PricingRepository interface {
	// Markups returns every configured markup percentage by key.
	Markups(ctx context.Context) (map[string]float64, error)
	// SetMarkup stores the markup percentage for a model.
	SetMarkup(ctx context.Context, kind, provider string, percent float64) error
}
