package llm

import "strings"

// textModelRate is a model's price in USD per 1M input/output tokens.
type textModelRate struct {
	prefix        string
	inputPerMTok  float64
	outputPerMTok float64
}

// textModelRates lists known per-1M-token rates, matched by model-name
// prefix (entries are ordered most specific first).
var textModelRates = []textModelRate{
	{"gpt-4o-mini", 0.15, 0.60},
	{"gpt-4o", 2.50, 10.00},
	{"deepseek-v4.1-flash-fast", 0.01, 0.08},
	{"gemini-3.1-pro", 2.00, 12.00},
	{"gemini-2.5-flash-lite", 0.10, 0.40},
	{"gemini-2.5-flash", 0.30, 2.50},
	{"gemini-2.5-pro", 1.25, 10.00},
	{"gemini-1.5-flash", 0.075, 0.30},
	{"gemini-1.5-pro", 1.25, 5.00},
}

// Average token counts of one post-ideas generation, used for pre-run
// cost estimates.
const (
	estimatedPromptTokens     = 1000
	estimatedCompletionTokens = 600
)

// CalculateLLMCost returns the USD cost of a call with the given token
// usage, or 0 when the model's rate is unknown.
func CalculateLLMCost(model string, promptTokens, completionTokens int) float64 {
	if c := estimateTextCostUSD(model, promptTokens, completionTokens); c != nil {
		return *c
	}
	return 0
}

// EstimateLLMCost returns the expected USD cost of one average post
// generation (~1,000 prompt + ~600 completion tokens).
func EstimateLLMCost(model string) float64 {
	return CalculateLLMCost(model, estimatedPromptTokens, estimatedCompletionTokens)
}

// estimateTextCostUSD converts token usage into a USD cost, or nil when the
// model's rate is unknown or no usage was reported.
func estimateTextCostUSD(model string, inputTokens, outputTokens int) *float64 {
	if inputTokens <= 0 && outputTokens <= 0 {
		return nil
	}
	model = strings.ToLower(model)
	for _, r := range textModelRates {
		if strings.HasPrefix(model, r.prefix) {
			cost := (float64(inputTokens)*r.inputPerMTok + float64(outputTokens)*r.outputPerMTok) / 1_000_000
			return &cost
		}
	}
	return nil
}
