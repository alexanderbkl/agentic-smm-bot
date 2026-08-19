package ports

import "context"

type PostIdeasRequest struct {
	ClientSystemPrompt string
	UserTopic          string
	Lang               string
}

const PostIdeasJSONContract = `Generate exactly 3 distinct post variations as a JSON object.
Schema:
{
  "variations": [
    { "caption": "...", "hashtags": ["...", "..."], "image_prompt": "..." },
    ...
  ]
}
Return ONLY valid JSON. No markdown fences, no extra text.`

type PostVariation struct {
	Caption     string
	Hashtags    []string
	ImagePrompt string
}

type PostIdeasResponse struct {
	Variations [3]PostVariation
}

type ModerationExplanationRequest struct {
	SystemPrompt string
	UserPrompt   string
	Lang         string
}

type LLMProvider interface {
	GeneratePostIdeas(ctx context.Context, req PostIdeasRequest) (*PostIdeasResponse, error)
	ExplainModeration(ctx context.Context, req ModerationExplanationRequest) (string, error)
}
