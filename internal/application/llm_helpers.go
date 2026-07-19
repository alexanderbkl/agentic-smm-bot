package application

import (
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

func buildClientSystemPrompt(c domain.Client) string {
	return fmt.Sprintf(`You are a professional social media manager for a brand called "%s".
Platform: %s. Content language: %s.
Brand material/description: %s.
Campaign goals: %s.

%s`,
		c.Name, c.Platform, c.Language, c.Material, c.Goals, ports.PostIdeasJSONContract)
}
