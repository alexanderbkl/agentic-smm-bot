package llm

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// The refuseless endpoint is OpenAI-compatible; this pins the request shape
// (bearer auth, configured model, JSON mode) and the per-token cost so a
// silent price or model change shows up as a failing test.
func TestRefuselessRunVideoTask(t *testing.T) {
	var gotAuth, gotModel string
	var gotJSONMode bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		gotModel, _ = body["model"].(string)
		_, gotJSONMode = body["response_format"]
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": `{"es":"hola"}`}}},
			"usage":   map[string]any{"prompt_tokens": 100, "completion_tokens": 200},
		})
	}))
	defer srv.Close()

	p := NewRefuselessProvider()
	p.apiKey = "test-key"
	p.baseURL = srv.URL

	resp, err := p.RunVideoTask(context.Background(), ports.VideoTaskRequest{
		SystemPrompt: "translate", UserPrompt: `{"lines":[]}`, JSONMode: true,
	})
	if err != nil {
		t.Fatalf("RunVideoTask: %v", err)
	}
	if gotAuth != "Bearer test-key" {
		t.Fatalf("auth header = %q", gotAuth)
	}
	if gotModel != defaultRefuselessModel {
		t.Fatalf("model = %q, want %q", gotModel, defaultRefuselessModel)
	}
	if !gotJSONMode {
		t.Fatal("response_format was not sent")
	}
	if resp.Text != `{"es":"hola"}` {
		t.Fatalf("text = %q", resp.Text)
	}
	want := 100*0.01/1e6 + 200*0.08/1e6
	if resp.CostUSD == nil || math.Abs(*resp.CostUSD-want) > 1e-12 {
		t.Fatalf("cost = %v, want %v", resp.CostUSD, want)
	}
}

func TestRefuselessModelRates(t *testing.T) {
	if got := CalculateLLMCost(defaultRefuselessModel, 1_000_000, 1_000_000); math.Abs(got-0.09) > 1e-9 {
		t.Fatalf("cost per M in+out = %v, want 0.09", got)
	}
}

func TestNewLLMProvidersIncludesDeepSeekOnlyWhenConfigured(t *testing.T) {
	t.Setenv("REFUSELESS_AI_API_KEY", "")
	if _, ok := NewLLMProviders()[ports.LLMProviderDeepSeek]; ok {
		t.Fatal("deepseek registered without a key")
	}
	if NewRefuselessRunner() != nil {
		t.Fatal("runner returned without a key")
	}

	t.Setenv("REFUSELESS_AI_API_KEY", "k")
	if _, ok := NewLLMProviders()[ports.LLMProviderDeepSeek]; !ok {
		t.Fatal("deepseek missing with a key")
	}
	if NewRefuselessRunner() == nil {
		t.Fatal("runner nil with a key")
	}
}
