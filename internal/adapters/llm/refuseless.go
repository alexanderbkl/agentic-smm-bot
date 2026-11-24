package llm

import (
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// refuseless.com resells DeepSeek V4.1 Flash Fast behind an
// OpenAI-compatible endpoint. It is roughly two orders of magnitude cheaper
// per token than the first-party models, which is what makes running the
// Video Studio translation pipeline for free-tier users viable.
const (
	refuselessURL          = "https://api.refuseless.com/v1/chat/completions"
	defaultRefuselessModel = "deepseek-v4.1-flash-fast"
)

// NewRefuselessProvider returns a provider backed by refuseless.com. The
// returned provider is unconfigured (empty key) when
// REFUSELESS_AI_API_KEY is unset; callers should check with
// RefuselessConfigured first.
func NewRefuselessProvider() *OpenAIProvider {
	model := strings.TrimSpace(os.Getenv("REFUSELESS_MODEL"))
	if model == "" {
		model = defaultRefuselessModel
	}
	return &OpenAIProvider{
		// Translation chunks are large; the default client has no timeout,
		// so give the remote model a generous but finite one.
		httpClient: &http.Client{Timeout: 180 * time.Second},
		apiKey:     strings.TrimSpace(os.Getenv("REFUSELESS_AI_API_KEY")),
		model:      model,
		baseURL:    refuselessURL,
		provider:   ports.LLMProviderDeepSeek,
		keyEnv:     "REFUSELESS_AI_API_KEY",
	}
}

// RefuselessConfigured reports whether a refuseless key is present.
func RefuselessConfigured() bool {
	return strings.TrimSpace(os.Getenv("REFUSELESS_AI_API_KEY")) != ""
}

// RefuselessModelLabel names the provider and model for startup logs.
func RefuselessModelLabel() string {
	p := NewRefuselessProvider()
	return p.label() + "/" + p.model
}
