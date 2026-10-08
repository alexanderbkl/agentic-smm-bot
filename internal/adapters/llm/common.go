package llm

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

func buildUserPrompt(req ports.PostIdeasRequest) string {
	topic := strings.TrimSpace(req.UserTopic)
	if topic == "" {
		topic = "AI decides the topic."
	}
	return fmt.Sprintf("Language: %s\nTopic: %s\n\n%s", req.Lang, topic, ports.PostIdeasJSONContract)
}

// buildModifyUserPrompt renders the user-turn prompt for ModifyPostIdea:
// the original variation (already serialized to text by the caller) plus
// the user's free-text edit instructions and the single-variation JSON
// contract.
func buildModifyUserPrompt(originalText, userInstructions string) string {
	return fmt.Sprintf(
		"Original post variation:\n%s\n\nUser instructions: %s\n\n%s",
		strings.TrimSpace(originalText),
		strings.TrimSpace(userInstructions),
		ports.ModifyPostIdeaJSONContract,
	)
}

// parsePostVariationResponse decodes a single-variation JSON object (the
// shape ModifyPostIdea's callers ask the LLM to return), mirroring
// parsePostIdeasResponse's decode of the 3-variation shape.
func parsePostVariationResponse(raw string) (*ports.PostVariation, error) {
	var dto struct {
		Caption     string   `json:"caption"`
		Hashtags    []string `json:"hashtags"`
		ImagePrompt string   `json:"image_prompt"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &dto); err != nil {
		return nil, fmt.Errorf("decode llm json response: %w", err)
	}
	return &ports.PostVariation{
		Caption:     strings.TrimSpace(dto.Caption),
		Hashtags:    dto.Hashtags,
		ImagePrompt: strings.TrimSpace(dto.ImagePrompt),
	}, nil
}

func parsePostIdeasResponse(raw string) (*ports.PostIdeasResponse, error) {
	var dto struct {
		Variations []struct {
			Caption     string   `json:"caption"`
			Hashtags    []string `json:"hashtags"`
			ImagePrompt string   `json:"image_prompt"`
		} `json:"variations"`
	}

	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &dto); err != nil {
		return nil, fmt.Errorf("decode llm json response: %w", err)
	}
	if len(dto.Variations) != 3 {
		return nil, fmt.Errorf("expected exactly 3 variations, got %d", len(dto.Variations))
	}

	resp := &ports.PostIdeasResponse{}
	for i := 0; i < 3; i++ {
		resp.Variations[i] = ports.PostVariation{
			Caption:     strings.TrimSpace(dto.Variations[i].Caption),
			Hashtags:    dto.Variations[i].Hashtags,
			ImagePrompt: strings.TrimSpace(dto.Variations[i].ImagePrompt),
		}
	}
	return resp, nil
}

func buildMotionUserPrompt(imagePrompt, postContext string) string {
	return fmt.Sprintf("Image prompt:\n%s\n\nPost context:\n%s",
		strings.TrimSpace(imagePrompt), strings.TrimSpace(postContext))
}

// parseMotionPromptResponse decodes the {"motion_prompt","negative_prompt"}
// JSON object returned for GenerateMotionPrompt.
func parseMotionPromptResponse(raw string) (string, string, error) {
	var dto struct {
		Motion   string `json:"motion_prompt"`
		Negative string `json:"negative_prompt"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &dto); err != nil {
		return "", "", fmt.Errorf("decode llm motion prompt response: %w", err)
	}
	motion := strings.TrimSpace(dto.Motion)
	if motion == "" {
		return "", "", fmt.Errorf("llm returned an empty motion prompt")
	}
	return motion, strings.TrimSpace(dto.Negative), nil
}

// textModelRate is a model's price in USD per 1M input/output tokens.
type textModelRate struct {
	prefix        string
	inputPerMTok  float64
	outputPerMTok float64
}

// textModelRates lists known per-1M-token rates, matched by longest
// model-name prefix (entries are ordered most specific first).
var textModelRates = []textModelRate{
	{"gpt-4o-mini", 0.15, 0.60},
	{"gpt-4o", 2.50, 10.00},
	{"gemini-2.5-flash", 0.30, 2.50},
	{"gemini-2.5-pro", 1.25, 10.00},
	{"gemini-1.5-flash", 0.075, 0.30},
	{"gemini-1.5-pro", 1.25, 5.00},
}

// estimateTextCostUSD converts token usage into an estimated USD cost, or
// nil when the model's rate is unknown or no usage was reported.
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
