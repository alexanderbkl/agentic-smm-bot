package application

import (
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

func buildClientSystemPrompt(c domain.Client) string {
	return fmt.Sprintf(`You are a professional social media manager for a brand called "%s".
Platform: %s. Content language: %s.
Brand material/description: %s.
Campaign goals: %s.

Generate exactly 3 distinct post variations as a JSON object.
Schema:
{
  "variations": [
    { "caption": "...", "hashtags": ["...", "..."], "image_prompt": "..." },
    ...
  ]
}
Return ONLY valid JSON. No markdown fences, no extra text.`,
		c.Name, c.Platform, c.Language, c.Material, c.Goals)
}
