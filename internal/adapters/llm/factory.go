package llm

import (
	"os"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

func NewLLMProvider(provider string) ports.LLMProvider {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "anthropic":
		return NewAnthropicProvider()
	case "gemini":
		return NewGeminiProvider()
	case "xai":
		return NewXAIProvider()
	case ports.LLMProviderDeepSeek, "refuseless":
		return NewRefuselessProvider()
	default:
		return NewOpenAIProvider()
	}
}

// NewLLMProviders instantiates every user-selectable LLM provider, keyed by
// provider name, so the create-post wizard can route per user choice.
// refuseless/DeepSeek only appears once a key is configured.
func NewLLMProviders() map[string]ports.LLMProvider {
	providers := map[string]ports.LLMProvider{
		ports.LLMProviderOpenAI: NewLLMProvider(ports.LLMProviderOpenAI),
		ports.LLMProviderGemini: NewLLMProvider(ports.LLMProviderGemini),
	}
	if RefuselessConfigured() {
		providers[ports.LLMProviderDeepSeek] = NewLLMProvider(ports.LLMProviderDeepSeek)
	}
	return providers
}

// NewRefuselessRunner returns the refuseless DeepSeek provider for the Video
// Studio (translation and video analysis), or nil when no key is configured
// so callers keep the main LLM.
func NewRefuselessRunner() ports.VideoTaskRunner {
	if !RefuselessConfigured() {
		return nil
	}
	return NewRefuselessProvider()
}

// Default cheap multimodal models for Video Studio shorts ranking.
const (
	DefaultGeminiVisionModel = "gemini-2.5-flash-lite"
	DefaultOpenAIVisionModel = "gpt-4o-mini"
)

// NewVideoVisionRunner returns the cheap vision model used to rank Video
// Studio shorts from frame grids, and a "provider/model" label for logs.
// provider is "gemini", "openai", "none"/"off", or empty/"auto" (Gemini when
// GEMINI_API_KEY is set, else OpenAI when OPENAI_API_KEY is set). It
// returns a nil runner when the provider is disabled, unknown or has no API
// key, so callers fall back to the main LLM.
func NewVideoVisionRunner(provider, model string) (ports.VideoTaskRunner, string) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	model = strings.TrimSpace(model)
	if provider == "" || provider == "auto" {
		switch {
		case os.Getenv("GEMINI_API_KEY") != "":
			provider = ports.LLMProviderGemini
		case os.Getenv("OPENAI_API_KEY") != "":
			provider = ports.LLMProviderOpenAI
		default:
			return nil, ""
		}
	}
	switch provider {
	case ports.LLMProviderGemini:
		p := NewGeminiProvider()
		if p.apiKey == "" {
			return nil, ""
		}
		p.model = firstNonEmpty(model, DefaultGeminiVisionModel)
		return p, provider + "/" + p.model
	case ports.LLMProviderOpenAI:
		p := NewOpenAIProvider()
		if p.apiKey == "" {
			return nil, ""
		}
		p.model = firstNonEmpty(model, DefaultOpenAIVisionModel)
		return p, provider + "/" + p.model
	default:
		return nil, ""
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
