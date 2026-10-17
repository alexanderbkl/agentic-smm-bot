package ports

import "context"

type PostIdeasRequest struct {
	ClientSystemPrompt string
	UserTopic          string
	Lang               string
	// ImagePromptLang is the language (e.g. the user's Telegram language
	// code) the image_prompt field must be written in. Empty falls back to
	// Lang.
	ImagePromptLang string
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
	// CostUSD is the generation cost for this variation when known (e.g.
	// after ModifyPostIdea), or nil.
	CostUSD *float64
}

type PostIdeasResponse struct {
	Variations [3]PostVariation
	// CostUSD is the estimated cost of the generation based on token
	// usage, or nil when usage/pricing is unknown.
	CostUSD *float64
}

// LLM provider names, used for the create-post provider selection
// callbacks and persisted alongside generated post drafts.
const (
	LLMProviderOpenAI    = "openai"
	LLMProviderGemini    = "gemini"
	LLMProviderAnthropic = "anthropic"
	LLMProviderXAI       = "xai"
)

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

// MotionPromptSystemPrompt instructs the LLM to act as a cinematic director
// producing a subtle Wan 2.5-optimized image-to-video motion prompt.
const MotionPromptSystemPrompt = `You are a cinematic director preparing a still image for image-to-video generation with the Wan 2.5 model.
Analyze BOTH the post draft text (post context) and the visual elements of the attached image (subject, composition, lighting, environment) when one is provided, together with the prompt that produced the image. Then write a subtle motion prompt (1-2 sentences) focused on gentle environmental movement (wind, light, particles, water, fabric, hair) and slow camera movement (push-in, pan, parallax). The subject must keep its pose and identity; avoid cuts, big actions and new objects.
Also write a negative prompt listing artifacts to avoid (e.g. distortion, morphing, flicker, extra limbs, text, watermark, jitter).
Return ONLY a JSON object: {"motion_prompt": "...", "negative_prompt": "..."}. No markdown fences, no extra text.`

// MotionPromptRefineSystemPrompt / NegativePromptRefineSystemPrompt instruct
// the LLM to rewrite an existing prompt so it incorporates the user's
// custom description (e.g. an action) while keeping its style.
const MotionPromptRefineSystemPrompt = `You refine image-to-video motion prompts for the Wan 2.5 model.
Rewrite the current motion prompt (1-3 sentences) so it incorporates the user's custom description (for example an action or specific movement) while keeping the existing environmental/camera movement where compatible.
Return ONLY the new motion prompt text. No quotes, no markdown, no extra text.`

const NegativePromptRefineSystemPrompt = `You refine negative prompts for the Wan 2.5 image-to-video model.
Rewrite the current negative prompt as a comma-separated list of things to avoid, incorporating the user's custom description while keeping the existing useful terms.
Return ONLY the new negative prompt text. No quotes, no markdown, no extra text.`

type LLMProvider interface {
	GeneratePostIdeas(ctx context.Context, req PostIdeasRequest) (*PostIdeasResponse, error)
	ExplainModeration(ctx context.Context, req ModerationExplanationRequest) (string, error)
	// ModifyPostIdea applies userInstructions to originalText (the
	// serialized caption/hashtags/image_prompt of a single post
	// variation), returning the updated PostVariation. systemPrompt is
	// the same client system prompt used for GeneratePostIdeas, so the
	// edit stays consistent with the client's voice/brand.
	ModifyPostIdea(ctx context.Context, systemPrompt, originalText, userInstructions string) (*PostVariation, error)
	// GenerateMotionPrompt deduces a subtle cinematic motion prompt and a
	// negative prompt for animating the image generated from imagePrompt,
	// using postContext (e.g. the post caption) as extra context. imageURL,
	// when non-empty, is a publicly reachable URL of the image itself;
	// vision-capable providers analyze it alongside the text.
	GenerateMotionPrompt(ctx context.Context, imagePrompt string, postContext string, imageURL string) (motion string, negative string, err error)
}
