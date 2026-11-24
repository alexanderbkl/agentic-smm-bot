package llm

import "testing"

func TestNewVideoVisionRunnerPicksCheapModel(t *testing.T) {
	cases := []struct {
		name, provider, model, gemini, openai, want string
	}{
		{name: "auto prefers gemini", gemini: "g", openai: "o", want: "gemini/" + DefaultGeminiVisionModel},
		{name: "auto falls back to openai", openai: "o", want: "openai/" + DefaultOpenAIVisionModel},
		{name: "auto without keys", want: ""},
		{name: "explicit model", provider: "OpenAI", model: "gpt-4.1-nano", gemini: "g", openai: "o", want: "openai/gpt-4.1-nano"},
		{name: "explicit provider without key", provider: "gemini", openai: "o", want: ""},
		{name: "disabled", provider: "none", gemini: "g", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GEMINI_API_KEY", tc.gemini)
			t.Setenv("OPENAI_API_KEY", tc.openai)
			runner, label := NewVideoVisionRunner(tc.provider, tc.model)
			if label != tc.want {
				t.Fatalf("label = %q, want %q", label, tc.want)
			}
			if (runner != nil) != (tc.want != "") {
				t.Fatalf("runner = %v, want non-nil only when a model is picked", runner)
			}
		})
	}
}
