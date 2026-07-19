package llm

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

const promptJSONContract = `Generate exactly 3 distinct post variations as a JSON object.
Schema:
{
  "variations": [
    { "caption": "...", "hashtags": ["...", "..."], "image_prompt": "..." },
    ...
  ]
}
Return ONLY valid JSON. No markdown fences, no extra text.`

func buildUserPrompt(req ports.PostIdeasRequest) string {
	topic := strings.TrimSpace(req.UserTopic)
	if topic == "" {
		topic = "AI decides the topic."
	}
	return fmt.Sprintf("Language: %s\nTopic: %s\n\n%s", req.Lang, topic, promptJSONContract)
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
