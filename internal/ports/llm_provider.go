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

// ModifyPostIdeaJSONContract mirrors PostIdeasJSONContract but for a single
// edited variation, used by ModifyPostIdea to apply targeted user
// instructions to one previously generated post variation instead of
// regenerating all 3 from scratch.
const ModifyPostIdeaJSONContract = `Modify the given post variation per the user's instructions and
return exactly one updated post variation as a JSON object.
Schema:
{ "caption": "...", "hashtags": ["...", "..."], "image_prompt": "..." }
Return ONLY valid JSON. No markdown fences, no extra text.`

type LLMProvider interface {
	GeneratePostIdeas(ctx context.Context, req PostIdeasRequest) (*PostIdeasResponse, error)
	ExplainModeration(ctx context.Context, req ModerationExplanationRequest) (string, error)
	// ModifyPostIdea applies userInstructions to originalText (the
	// serialized caption/hashtags/image_prompt of a single post
	// variation), returning the updated PostVariation. systemPrompt is
	// the same client system prompt used for GeneratePostIdeas, so the
	// edit stays consistent with the client's voice/brand.
	ModifyPostIdea(ctx context.Context, systemPrompt, originalText, userInstructions string) (*PostVariation, error)
}
