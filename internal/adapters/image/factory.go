package image

import (
	"os"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// NewImageProviders wires up every supported ports.ImageProvider adapter,
// keyed by provider name. Unlike ports.LLMProvider (a single configured
// provider selected via LLM_PROVIDER), both image providers are made
// available simultaneously so the user can pick per-tap which one to use
// under each generated post/image-prompt draft.
func NewImageProviders() map[string]ports.ImageProvider {
	providers := map[string]ports.ImageProvider{
		ports.ImageProviderDALLE: NewDALLEProvider(),
	}
	// Nano Banana 2 is only offered when a Gemini key is configured.
	if os.Getenv("GEMINI_API_KEY") != "" {
		providers[ports.ImageProviderGemini] = NewGeminiProvider()
	}
	return providers
}
