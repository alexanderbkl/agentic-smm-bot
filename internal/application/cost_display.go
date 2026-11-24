package application

import (
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// Published per-unit prices used for the pre-generation estimates shown in
// Telegram. Actual costs come from the providers' own CostUSD.
const (
	estimatedImageCostUSD     = 0.04
	geminiImageCostUSD        = 0.067
	wanVideoPricePerSecondUSD = 0.05
	xaiVideoPricePerSecondUSD = 0.14
	xaiVideoPerInputImageUSD  = 0.01
	estimatedTextPromptTokens = 1000
	estimatedTextOutputTokens = 600
	gpt4oInputPerTokenUSD     = 0.0000025
	gpt4oOutputPerTokenUSD    = 0.000010
	gemini31InputPerTokenUSD  = 0.000002
	gemini31OutputPerTokenUSD = 0.000012
	// refuseless DeepSeek V4.1 Flash Fast: $0.01 / $0.08 per 1M tokens.
	deepseekInputPerTokenUSD  = 0.00000001
	deepseekOutputPerTokenUSD = 0.00000008
)

func formatCostUSD(cost float64) string {
	return fmt.Sprintf("%.4f", cost)
}

// estimateTextCostUSD returns the expected cost of one post generation for
// the given ports.LLMProvider* name.
func estimateTextCostUSD(llmName string) float64 {
	switch llmName {
	case ports.LLMProviderGemini:
		return estimatedTextPromptTokens*gemini31InputPerTokenUSD + estimatedTextOutputTokens*gemini31OutputPerTokenUSD
	case ports.LLMProviderDeepSeek:
		return estimatedTextPromptTokens*deepseekInputPerTokenUSD + estimatedTextOutputTokens*deepseekOutputPerTokenUSD
	}
	return estimatedTextPromptTokens*gpt4oInputPerTokenUSD + estimatedTextOutputTokens*gpt4oOutputPerTokenUSD
}

// estimateImageCostUSD returns the expected cost of one image from the
// given ports.ImageProvider* name.
func estimateImageCostUSD(providerName string) float64 {
	if providerName == ports.ImageProviderGemini {
		return geminiImageCostUSD
	}
	return estimatedImageCostUSD
}

// estimateVideoCostUSD returns the expected cost of a video of
// durationSeconds (non-positive falls back to the minimum duration).
func estimateVideoCostUSD(providerName string, durationSeconds int) float64 {
	if durationSeconds <= 0 {
		durationSeconds = ports.MinVideoDurationSeconds
	}
	if providerName == ports.VideoProviderXAI {
		return float64(durationSeconds)*xaiVideoPricePerSecondUSD + xaiVideoPerInputImageUSD
	}
	return float64(durationSeconds) * wanVideoPricePerSecondUSD
}

// estCostLine renders the "Est. cost" line.
func estCostLine(lang i18n.Language, cost float64) string {
	return i18n.T(lang, "generation.est_cost", formatCostUSD(cost))
}

// actualCostLine renders just the "💰 Cost" line, or "" when cost is unknown.
func actualCostLine(lang i18n.Language, cost *float64) string {
	if cost == nil {
		return ""
	}
	return "💰 " + i18n.T(lang, "generation.actual_cost", formatCostUSD(*cost))
}

// withActualCost appends the "💰 Cost" line to text when cost is known.
func withActualCost(lang i18n.Language, text string, cost *float64) string {
	if cost == nil {
		return text
	}
	return text + "\n\n💰 " + i18n.T(lang, "generation.actual_cost", formatCostUSD(*cost))
}

// priceSuffix renders a compact " · $0.04" for appending to button labels
// (Telegram truncates long labels on narrow screens).
func priceSuffix(cost float64) string {
	if cost < 0.001 {
		return fmt.Sprintf(" · $%.4f", cost)
	}
	if cost < 0.01 {
		return fmt.Sprintf(" · $%.3f", cost)
	}
	return fmt.Sprintf(" · $%.2f", cost)
}

// videoProviderButtonText is the provider button label with the estimated
// cost of a minimum-length video.
func videoProviderButtonText(lang i18n.Language, name string) string {
	return i18n.T(lang, "button.video_provider_"+name) + priceSuffix(estimateVideoCostUSD(name, 0))
}
