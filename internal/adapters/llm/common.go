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
	imageLang := strings.TrimSpace(req.ImagePromptLang)
	if imageLang == "" {
		imageLang = req.Lang
	}
	return fmt.Sprintf("Language: %s\nImage prompt language: %s (write every image_prompt strictly in this language, not in English unless it is English)\nTopic: %s\n\n%s", req.Lang, imageLang, topic, ports.PostIdeasJSONContract)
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
