package image

import "strings"

// dallePricingUSD is a static price-per-image matrix keyed by model, then by
// size, mirroring OpenAI's published per-image pricing
// (https://openai.com/api/pricing/). It replaces the previous
// header-extraction approach (`x-openai-cost`/`openai-cost-usd`/...), which
// OpenAI's Images API does not reliably (or ever) send: instead, cost is
// now computed deterministically from the request's own model+size, which
// is always known ahead of the call.
//
// gpt-image-1's official pricing is quality-tiered (low/medium/high); since
// this adapter never sets a `quality` parameter (OpenAI defaults it to
// "auto", i.e. server-selected) the "medium" tier price is used as a
// reasonable, documented approximation for both GenerateImage and
// EditImage calls using gpt-image-1.
var dallePricingUSD = map[string]map[string]float64{
	"dall-e-3": {
		"1024x1024": 0.040,
		"1024x1792": 0.080,
		"1792x1024": 0.080,
	},
	"dall-e-2": {
		"1024x1024": 0.020,
		"512x512":   0.018,
		"256x256":   0.016,
	},
	"gpt-image-1": {
		"1024x1024": 0.042,
		"1024x1536": 0.063,
		"1536x1024": 0.063,
	},
}

// defaultImageCostUSD is used when model/size isn't found in
// dallePricingUSD (e.g. a newer/unlisted model or size was configured via
// IMAGE_MODEL/DALLE_IMAGE_SIZE), so CostUSD is still populated with a
// best-effort estimate instead of being left nil.
const defaultImageCostUSD = 0.040

// calculateImageCostUSD returns the deterministic per-image cost in USD for
// the given model+size, based on dallePricingUSD, falling back to
// defaultImageCostUSD for unrecognized model/size combinations so
// GeneratedImageAsset.CostUSD is never left nil.
func calculateImageCostUSD(model, size string) *float64 {
	normalizedModel := strings.ToLower(strings.TrimSpace(model))
	normalizedSize := strings.ToLower(strings.TrimSpace(size))

	if bySize, ok := dallePricingUSD[normalizedModel]; ok {
		if price, ok := bySize[normalizedSize]; ok {
			cost := price
			return &cost
		}
	}

	cost := defaultImageCostUSD
	return &cost
}
