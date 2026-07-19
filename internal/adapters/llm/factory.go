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
