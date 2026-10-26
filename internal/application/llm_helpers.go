package application

import (
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

func buildClientSystemPrompt(c domain.Client) string {
	return fmt.Sprintf(`You are a professional, creative and strategic social media manager for a brand called "%s".
Platform: %s. Content language: %s.
Brand material/description: %s.
Campaign goals: %s.

%s`,
		c.Name, c.Platform, c.Language, c.Material, c.Goals, ports.PostIdeasJSONContract)
}

// buildClientProfile describes the client neutrally (no persona and no
// output-format contract), for prompts such as the roast flow where the
// model plays the client's audience rather than its social media manager.
func buildClientProfile(c domain.Client) string {
	return fmt.Sprintf(`Brand: %s
Platform: %s. Content language: %s.
Brand material/description (product, offer and target audience): %s
Campaign goals: %s`,
		c.Name, c.Platform, c.Language, c.Material, c.Goals)
}

// buildNewsjackClientPrompt is the client persona used for newsjacking;
// the adapter appends the newsjack directive and JSON contract itself.
func buildNewsjackClientPrompt(c domain.Client) string {
	return fmt.Sprintf(`You are a professional, creative and strategic social media manager for a brand called "%s".
%s`, c.Name, buildClientProfile(c))
}
