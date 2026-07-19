package ports

import "context"

type PostIdeasRequest struct {
	ClientSystemPrompt string
	UserTopic          string
	Lang               string
}

type PostVariation struct {
	Caption     string
	Hashtags    []string
	ImagePrompt string
}

type PostIdeasResponse struct {
	Variations [3]PostVariation
}

type LLMProvider interface {
	GeneratePostIdeas(ctx context.Context, req PostIdeasRequest) (*PostIdeasResponse, error)
}
