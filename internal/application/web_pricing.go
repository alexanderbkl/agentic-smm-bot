package application

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// ErrInvalidInput is returned by WebUseCase methods when a request
// parameter (e.g. an unknown model/provider name) is invalid, so the HTTP
// handler can map it to a 400.
var ErrInvalidInput = errors.New("invalid input")

// ErrReferralsUnavailable is returned when the referral program isn't
// configured for the web API.
var ErrReferralsUnavailable = errors.New("referral program is not available")

// ModelPrice is one selectable model and its estimated cost of a single
// generation (markup included).
type ModelPrice struct {
	Provider         string
	Label            string
	MarkupPercent    float64
	EstimatedCostUSD float64
}

// VideoModelPrice extends ModelPrice with the per-second rule used to price
// a video of any allowed duration. The unit prices are provider costs;
// markup is applied on top (see MarkupPercent).
type VideoModelPrice struct {
	ModelPrice
	PricePerSecondUSD   float64
	PerInputImageUSD    float64
	MinDurationSeconds  int
	MaxDurationSeconds  int
	DurationStepSeconds int
}

// PricingMatrix is the static pricing rules the web UI uses to show an
// estimate before a generation is started.
type PricingMatrix struct {
	Text  []ModelPrice
	Image []ModelPrice
	Video []VideoModelPrice
}

var (
	textModelLabels  = map[string]string{ports.LLMProviderOpenAI: "ChatGPT (GPT-4o)", ports.LLMProviderGemini: "Gemini", ports.LLMProviderDeepSeek: "DeepSeek V4.1 Flash (refuseless)"}
	imageModelLabels = map[string]string{ports.ImageProviderDALLE: "GPT Image (OpenAI)", ports.ImageProviderGemini: "Nano Banana 2 (Gemini)"}
	videoModelLabels = map[string]string{ports.VideoProviderWan25: "Wan 2.5 (fal.ai)", ports.VideoProviderXAI: "xAI Imagine Video"}
)

// SetLLMProviders registers the user-selectable text LLMs.
func (w *WebUseCase) SetLLMProviders(providers map[string]ports.LLMProvider) {
	w.llms = providers
}

// SetPricingRepository makes estimates and credit checks include the
// admin-configured per-model markup.
func (w *WebUseCase) SetPricingRepository(p ports.PricingRepository) {
	w.pricing = p
}

func (w *WebUseCase) markups(ctx context.Context) map[string]float64 {
	if w.pricing == nil {
		return nil
	}
	m, err := w.pricing.Markups(ctx)
	if err != nil {
		return nil
	}
	return m
}

func markupKey(kind, provider string) string { return kind + ":" + provider }

// PricingMatrix lists every configured model with its estimated cost.
func (w *WebUseCase) PricingMatrix(ctx context.Context) PricingMatrix {
	markups := w.markups(ctx)
	out := PricingMatrix{Text: []ModelPrice{}, Image: []ModelPrice{}, Video: []VideoModelPrice{}}

	for _, name := range sortedKeys(w.llms) {
		label, ok := textModelLabels[name]
		if !ok {
			continue
		}
		pct := markups[markupKey(domain.UsageKindText, name)]
		out.Text = append(out.Text, ModelPrice{Provider: name, Label: label, MarkupPercent: pct,
			EstimatedCostUSD: domain.ApplyMarkup(estimateTextCostUSD(name), pct)})
	}
	for _, name := range sortedKeys(w.imageProviders) {
		label, ok := imageModelLabels[name]
		if !ok {
			continue
		}
		pct := markups[markupKey(domain.UsageKindImage, name)]
		out.Image = append(out.Image, ModelPrice{Provider: name, Label: label, MarkupPercent: pct,
			EstimatedCostUSD: domain.ApplyMarkup(estimateImageCostUSD(name), pct)})
	}
	for _, name := range []string{ports.VideoProviderWan25, ports.VideoProviderXAI} {
		if _, ok := w.videoProviders[name]; !ok {
			continue
		}
		pct := markups[markupKey(domain.UsageKindVideo, name)]
		perSecond, perImage := wanVideoPricePerSecondUSD, 0.0
		if name == ports.VideoProviderXAI {
			perSecond, perImage = xaiVideoPricePerSecondUSD, xaiVideoPerInputImageUSD
		}
		out.Video = append(out.Video, VideoModelPrice{
			ModelPrice: ModelPrice{Provider: name, Label: videoModelLabels[name], MarkupPercent: pct,
				EstimatedCostUSD: domain.ApplyMarkup(estimateVideoCostUSD(name, 0), pct)},
			PricePerSecondUSD:   perSecond,
			PerInputImageUSD:    perImage,
			MinDurationSeconds:  ports.MinVideoDurationSeconds,
			MaxDurationSeconds:  ports.MaxVideoDurationSeconds,
			DurationStepSeconds: ports.VideoDurationStepSeconds,
		})
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// resolveLLM returns the requested text LLM (empty name = the default one).
func (w *WebUseCase) resolveLLM(name string) (ports.LLMProvider, string, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return w.llm, "", nil
	}
	if p, ok := w.llms[name]; ok && p != nil {
		return p, name, nil
	}
	return nil, "", fmt.Errorf("%w: unknown text model %q", ErrInvalidInput, name)
}

// textCostEstimate is the amount to reserve for one text generation: the
// chosen model's estimate, or the dearer of the two when none was chosen.
func (w *WebUseCase) textCostEstimate(ctx context.Context, name string) float64 {
	markups := w.markups(ctx)
	est := func(n string) float64 {
		return domain.ApplyMarkup(estimateTextCostUSD(n), markups[markupKey(domain.UsageKindText, n)])
	}
	if name != "" {
		return est(name)
	}
	return maxFloat(est(ports.LLMProviderOpenAI), est(ports.LLMProviderGemini))
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// normalizeVideoDuration validates a requested duration (0 = default).
func normalizeVideoDuration(seconds int) (int, error) {
	if seconds == 0 {
		return ports.MinVideoDurationSeconds, nil
	}
	if seconds < ports.MinVideoDurationSeconds || seconds > ports.MaxVideoDurationSeconds || seconds%ports.VideoDurationStepSeconds != 0 {
		return 0, fmt.Errorf("%w: duration_seconds must be %d-%d in steps of %d", ErrInvalidInput,
			ports.MinVideoDurationSeconds, ports.MaxVideoDurationSeconds, ports.VideoDurationStepSeconds)
	}
	return seconds, nil
}

// --- Referrals -----------------------------------------------------------

// ReferralModel is the referral terms and earnings of one model.
type ReferralModel struct {
	Provider        string
	Kind            string
	Label           string
	MarkupPercent   float64
	ReferrerPercent float64
	EarnedUSD       float64
}

// ReferralOverview mirrors the Telegram referral screen.
type ReferralOverview struct {
	Code             string
	Link             string
	ReferredCount    int64
	TotalEarnedUSD   float64
	SharePercent     float64
	SignupBonusUSD   float64
	ReferredBonusUSD float64
	Models           []ReferralModel
	// WithdrawalsEnabled reports whether the balance fields are populated.
	WithdrawalsEnabled bool
	AvailableUSD       float64
	ReservedUSD        float64
	MinRedeemUSD       float64
}

// SetReferrals enables the referral program on the web API. botUsername
// builds the Telegram deeplink shared with friends.
func (w *WebUseCase) SetReferrals(r ports.ReferralRepository, withdrawals ports.WithdrawalRepository, botUsername string) {
	w.referrals = r
	w.withdrawals = withdrawals
	w.botUsername = strings.TrimPrefix(botUsername, "@")
}

// GetReferral returns the user's referral link, stats and balance.
func (w *WebUseCase) GetReferral(ctx context.Context, userID int64) (*ReferralOverview, error) {
	if w.referrals == nil {
		return nil, ErrReferralsUnavailable
	}
	stats, err := w.referrals.Stats(ctx, userID)
	if err != nil {
		return nil, err
	}
	markups := w.markups(ctx)
	earned := make(map[string]float64, len(stats.ByModel))
	for _, e := range stats.ByModel {
		earned[e.Kind+":"+e.Provider] = e.EarnedUSD
	}

	o := &ReferralOverview{
		Code:             stats.Code,
		ReferredCount:    stats.ReferredCount,
		TotalEarnedUSD:   stats.TotalUSD,
		SharePercent:     domain.ReferralShare * 100,
		SignupBonusUSD:   domain.SignupBonusUSD,
		ReferredBonusUSD: domain.ReferredBonusUSD,
		MinRedeemUSD:     domain.MinWithdrawalUSD,
		Models:           make([]ReferralModel, 0, len(pricedModels)),
	}
	if w.botUsername != "" {
		o.Link = fmt.Sprintf("https://t.me/%s?start=%s%s", w.botUsername, domain.ReferralStartPrefix, stats.Code)
	}
	for _, m := range pricedModels {
		pct := markups[m.key()]
		o.Models = append(o.Models, ReferralModel{
			Provider: m.Provider, Kind: m.Kind, Label: m.Label,
			MarkupPercent: pct, ReferrerPercent: pct * domain.ReferralShare, EarnedUSD: earned[m.key()],
		})
	}
	if w.withdrawals != nil {
		bal, err := w.withdrawals.Balance(ctx, userID)
		if err != nil {
			return nil, err
		}
		o.WithdrawalsEnabled = true
		o.AvailableUSD = bal.AvailableUSD()
		o.ReservedUSD = bal.ReservedUSD
	}
	return o, nil
}

// RedeemReferral moves amountUSD (or the whole available balance when
// amountUSD <= 0) of referral earnings into the user's bot credit.
func (w *WebUseCase) RedeemReferral(ctx context.Context, userID int64, amountUSD float64) (float64, error) {
	if w.withdrawals == nil {
		return 0, ErrReferralsUnavailable
	}
	if amountUSD <= 0 {
		bal, err := w.withdrawals.Balance(ctx, userID)
		if err != nil {
			return 0, err
		}
		amountUSD = bal.AvailableUSD()
	}
	amountUSD = domain.RoundCents(amountUSD)
	if err := w.withdrawals.Redeem(ctx, userID, amountUSD); err != nil {
		return 0, err
	}
	return amountUSD, nil
}
