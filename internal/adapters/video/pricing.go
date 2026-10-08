// Package video contains ports.VideoProvider adapters for turning a
// previously generated image into a short motion video.
package video

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// falPricingCacheTTL bounds how long a fetched fal.ai unit price is reused
// before being re-fetched, so GenerateVideo doesn't hit fal.ai's pricing
// endpoint on every single call while still picking up published price
// changes reasonably quickly.
const falPricingCacheTTL = 1 * time.Hour

// falPricingURL is fal.ai's model pricing endpoint. It is queried with an
// `endpoint_id` query parameter identifying the model (e.g.
// "fal-ai/wan-25-preview/image-to-video").
var falPricingURL = "https://api.fal.ai/v1/models/pricing"

// staticWanUnitPriceUSD is a fallback static per-second unit price (in
// USD) used when fetching live pricing from falPricingURL fails (e.g.
// network error, unexpected response shape, or missing API key). It
// mirrors fal.ai's published Wan 2.5 image-to-video pricing as of this
// writing and is deliberately conservative; operators can override it via
// WAN_VIDEO_UNIT_PRICE_USD without waiting for a code change.
const staticWanUnitPriceUSD = 0.05

// falPriceCache holds the last successfully fetched (or overridden) unit
// price for a given fal.ai model endpoint, keyed by model id, so repeated
// GenerateVideo calls reuse it until it goes stale.
type falPriceCache struct {
	mu    sync.Mutex
	price map[string]cachedPrice
}

type cachedPrice struct {
	unitPriceUSD float64
	fetchedAt    time.Time
}

// globalFalPriceCache is process-wide (rather than per-provider instance)
// so every FalWan25Provider sharing the same model id shares one cache
// entry/TTL.
var globalFalPriceCache = &falPriceCache{price: make(map[string]cachedPrice)}

// falPricingResponse is fal.ai's response shape from GET
// /v1/models/pricing?endpoint_id=.... The exact field used depends on how
// fal.ai prices the endpoint: per-second video models report a
// "price_per_second" (or generic "unit_price"); this adapter accepts
// either, preferring the more specific field when both are present.
type falPricingResponse struct {
	Prices []struct {
		EndpointID string   `json:"endpoint_id"`
		UnitPrice  *float64 `json:"unit_price"`
		Unit       string   `json:"unit"`
	} `json:"prices"`
	PricePerSecond *float64 `json:"price_per_second"`
	UnitPrice      *float64 `json:"unit_price"`
	Price          *float64 `json:"price"`
}

// unitPriceUSD returns the current per-second USD price for p.model,
// preferring a live value fetched from falPricingURL (cached for
// falPricingCacheTTL) and falling back to WAN_VIDEO_UNIT_PRICE_USD (if
// set) or staticWanUnitPriceUSD when the fetch fails or hasn't succeeded
// yet.
func (p *FalWan25Provider) unitPriceUSD(ctx context.Context) float64 {
	if cached, ok := globalFalPriceCache.get(p.model); ok {
		return cached
	}

	price, err := p.fetchUnitPriceUSD(ctx)
	if err != nil {
		return fallbackWanUnitPriceUSD()
	}

	globalFalPriceCache.set(p.model, price)
	return price
}

// fetchUnitPriceUSD performs the live GET falPricingURL?endpoint_id=p.model
// call and extracts a per-second unit price from the response.
func (p *FalWan25Provider) fetchUnitPriceUSD(ctx context.Context) (float64, error) {
	if p.apiKey == "" {
		return 0, fmt.Errorf("FAL_KEY is required to fetch fal.ai pricing")
	}

	endpoint := falPricingURL + "?" + url.Values{"endpoint_id": {p.model}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, fmt.Errorf("build fal.ai pricing request: %w", err)
	}
	p.setHeaders(req)

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("call fal.ai pricing endpoint: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("read fal.ai pricing response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return 0, fmt.Errorf("fal.ai pricing endpoint returned status %d: %s", resp.StatusCode, string(body))
	}

	var out falPricingResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return 0, fmt.Errorf("decode fal.ai pricing response: %w", err)
	}

	for _, entry := range out.Prices {
		if entry.UnitPrice == nil || *entry.UnitPrice <= 0 {
			continue
		}
		if entry.EndpointID != "" && entry.EndpointID != p.model {
			continue
		}
		if entry.Unit != "" && !strings.HasPrefix(strings.ToLower(entry.Unit), "second") {
			continue
		}
		return *entry.UnitPrice, nil
	}

	switch {
	case out.PricePerSecond != nil:
		return *out.PricePerSecond, nil
	case out.UnitPrice != nil:
		return *out.UnitPrice, nil
	case out.Price != nil:
		return *out.Price, nil
	default:
		return 0, fmt.Errorf("fal.ai pricing response had no recognized price field")
	}
}

// calculateVideoCostUSD multiplies the resolved per-second unit price by
// totalDurationSeconds (the sum of every generated chunk's duration, so
// multi-chunk >10s videos are priced for their full accumulated duration,
// not just a single chunk) to produce the final CostUSD persisted
// alongside a generated video, replacing the previous unreliable
// header-extraction approach (x-fal-request-cost/...). When
// totalDurationSeconds is <= 0 (not explicitly supplied by the caller),
// it falls back to parsing p.duration (the provider's single-call
// default), and finally to 5 seconds if that isn't a valid positive
// number either.
func (p *FalWan25Provider) calculateVideoCostUSD(ctx context.Context, totalDurationSeconds float64) *float64 {
	if totalDurationSeconds <= 0 {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(p.duration), 64)
		if err != nil || parsed <= 0 {
			parsed = 5
		}
		totalDurationSeconds = parsed
	}

	cost := p.unitPriceUSD(ctx) * totalDurationSeconds
	return &cost
}

func (c *falPriceCache) get(model string) (float64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.price[model]
	if !ok || time.Since(entry.fetchedAt) > falPricingCacheTTL {
		return 0, false
	}
	return entry.unitPriceUSD, true
}

func (c *falPriceCache) set(model string, unitPriceUSD float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.price[model] = cachedPrice{unitPriceUSD: unitPriceUSD, fetchedAt: time.Now()}
}

// fallbackWanUnitPriceUSD returns WAN_VIDEO_UNIT_PRICE_USD when set to a
// valid positive float, otherwise staticWanUnitPriceUSD.
func fallbackWanUnitPriceUSD() float64 {
	if raw := strings.TrimSpace(os.Getenv("WAN_VIDEO_UNIT_PRICE_USD")); raw != "" {
		if value, err := strconv.ParseFloat(raw, 64); err == nil && value > 0 {
			return value
		}
	}
	return staticWanUnitPriceUSD
}
