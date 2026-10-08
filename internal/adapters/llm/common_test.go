package llm

import "testing"

func TestParsePostIdeasResponse(t *testing.T) {
	raw := `{"variations":[{"caption":"c1","hashtags":["#a","#b"],"image_prompt":"p1"},{"caption":"c2","hashtags":["#c"],"image_prompt":"p2"},{"caption":"c3","hashtags":["#d"],"image_prompt":"p3"}]}`

	resp, err := parsePostIdeasResponse(raw)
	if err != nil {
		t.Fatalf("expected parse success, got error: %v", err)
	}
	if resp.Variations[0].Caption != "c1" || len(resp.Variations[2].Hashtags) != 1 {
		t.Fatalf("unexpected parsed response: %+v", resp)
	}
}

func TestParsePostIdeasResponseRejectsWrongCount(t *testing.T) {
	raw := `{"variations":[{"caption":"c1","hashtags":["#a"],"image_prompt":"p1"}]}`

	if _, err := parsePostIdeasResponse(raw); err == nil {
		t.Fatal("expected error when response does not contain exactly 3 variations")
	}
}

func TestEstimateTextCostUSD(t *testing.T) {
	got := estimateTextCostUSD("gpt-4o", 1_000_000, 1_000_000)
	if got == nil || *got != 12.5 {
		t.Fatalf("gpt-4o cost = %v, want 12.5", got)
	}
	if estimateTextCostUSD("unknown-model", 10, 10) != nil {
		t.Fatal("expected nil for unknown model")
	}
	if estimateTextCostUSD("gpt-4o", 0, 0) != nil {
		t.Fatal("expected nil without usage")
	}
}
