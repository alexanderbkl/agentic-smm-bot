package llm

import (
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
	default:
		return NewOpenAIProvider()
	}
}

// NewLLMProviders instantiates every user-selectable LLM provider, keyed by
// provider name, so the create-post wizard can route per user choice.
func NewLLMProviders() map[string]ports.LLMProvider {
	return map[string]ports.LLMProvider{
		ports.LLMProviderOpenAI: NewLLMProvider(ports.LLMProviderOpenAI),
		ports.LLMProviderGemini: NewLLMProvider(ports.LLMProviderGemini),
	}
}
