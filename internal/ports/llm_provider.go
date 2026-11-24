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
    { "caption": "...", "caption_instagram": "...", "caption_tiktok": "...", "caption_linkedin": "...", "hashtags": ["...", "..."], "image_prompt": "..." },
    ...
  ]
}
` + PlatformCaptionsGuidance + `
Return ONLY valid JSON. No markdown fences, no extra text.`

// PlatformCaptionsGuidance tells the LLM how to split one post idea into
// platform-specific copy (Omni-Channel Splitter).
const PlatformCaptionsGuidance = `Field rules:
- "caption": the generic post copy (used as a fallback).
- "caption_instagram": Instagram version: a longer narrative (story/value), line breaks for readability, ends with an engagement prompt (question or call to action). Do NOT include hashtags inside it; put 10-20 relevant hashtags (mix of broad and niche) in "hashtags".
- "caption_tiktok": TikTok version: a fast scroll-stopping hook in the first line, short punchy sentences optimized for on-screen text/voiceover, max ~150 characters, with at most 3 hashtags inline at the end.
- "caption_linkedin": LinkedIn version (professional yet engaging, Taplio style): the first 2 lines are a strong hook that earns the "see more" click; then short 1-2 sentence paragraphs separated by blank lines (narrow feed readability), concrete insight or story, ends with a question or call to action inviting comments. Up to ~1300 characters (hard limit 3000), no emojis spam (at most 2), and 3-5 targeted hashtags on the last line.
- "hashtags": Instagram hashtags, each starting with #.
- "image_prompt": a detailed visual description for an image generator.`

type PostVariation struct {
	// Caption is the generic copy, kept as the fallback when a
	// platform-specific variant is empty.
	Caption string
	// CaptionInstagram is a longer narrative version with an engagement
	// prompt (hashtags live in Hashtags).
	CaptionInstagram string
	// CaptionTikTok is a short hook optimized for on-screen text/voiceover
	// with minimal inline hashtags.
	CaptionTikTok string
	// CaptionLinkedIn is a professional-tone version with a 2-line hook,
	// short paragraphs and a few targeted hashtags (limit 3000 chars).
	CaptionLinkedIn string
	Hashtags        []string
	ImagePrompt     string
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
	// LLMProviderDeepSeek is the refuseless.com-hosted DeepSeek V4.1 Flash
	// Fast: OpenAI-compatible, roughly 100x cheaper per token than GPT-4o,
	// and vision-capable.
	LLMProviderDeepSeek = "deepseek"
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
return exactly one updated post variation as a single flat JSON object
(NOT wrapped in "variations" and NOT an array; ignore any earlier instruction to return 3 variations).
Apply the user's instructions faithfully and keep every field filled in.
Schema:
{ "caption": "...", "caption_instagram": "...", "caption_tiktok": "...", "caption_linkedin": "...", "hashtags": ["...", "..."], "image_prompt": "..." }
` + PlatformCaptionsGuidance + `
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

// NewsjackSystemDirective is appended to the client system prompt for
// GenerateNewsjackIdeas ("Newsjack" / instant trend adapter).
const NewsjackSystemDirective = `NEWSJACKING MODE.
You will receive a trending item (a URL with optional page metadata, a tweet, or a news headline).
1. Analyze what the trend is about, why it is culturally relevant right now, and its tone (serious, playful, controversial).
2. Find a genuine, tasteful bridge between the trend and the brand's material and campaign goals above. Never trivialize tragedies, disasters, deaths or sensitive political topics; if the trend is sensitive, pivot to a respectful, value-driven angle.
3. Each of the 3 variations must use a different bridging angle (e.g. expert take, humorous/relatable, practical tip/offer) and reference the trend explicitly in the first line so the connection is obvious.
Do not invent facts about the trend beyond what is given; keep claims about it generic if unsure.`

// RoastSystemPrompt instructs the LLM to act as the client's target
// audience and critique a draft (CritiqueDraft / "Roast My Draft").
const RoastSystemPrompt = `You are the target audience described in the following client profile. Review the attached draft and provide harsh, constructive feedback based on your demographics, pain points, and desires.
Stay in character as a typical member of that audience (infer demographics, pain points and desires from the profile). Be blunt and specific, never rude for its own sake.
Structure your answer in plain text (no markdown tables, no JSON) with these sections:
1. First impression (would you stop scrolling? why / why not) and a score from 1 to 10.
2. What works.
3. What does not work (copy, visual, hook, call to action, tone, relevance to you).
4. Concrete fixes: 3-5 actionable bullet points.
5. A rewritten hook (one line) that would make you engage.
Keep it under 250 words.`

// DraftCritique is the result of CritiqueDraft.
type DraftCritique struct {
	Text string
	// CostUSD is the estimated cost of the call, or nil when unknown.
	CostUSD *float64
}

// VideoTaskRequest is a generic text (+ optional vision) completion used by
// the Video Studio for transcript translation, video analysis and short
// ranking. Introducing one generic method (rather than a method per task)
// keeps every provider adapter small while letting the application own all
// prompts and JSON contracts.
type VideoTaskRequest struct {
	SystemPrompt string
	UserPrompt   string
	// Images are raw image bytes analyzed alongside the prompt (e.g. a
	// contact-sheet JPEG of the video). Providers without vision support
	// ignore them.
	Images [][]byte
	// JSONMode asks providers with native JSON support to constrain the
	// response to a JSON object.
	JSONMode bool
}

// VideoTaskRunner is the subset of LLMProvider the Video Studio needs for
// multimodal tasks, so a cheaper vision-only model can be plugged in.
type VideoTaskRunner interface {
	RunVideoTask(ctx context.Context, req VideoTaskRequest) (*VideoTaskResponse, error)
}

// VideoTaskResponse is the raw completion plus its estimated cost.
type VideoTaskResponse struct {
	Text    string
	CostUSD *float64
}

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
	// GenerateNewsjackIdeas reads trendInput (a trending URL, tweet or
	// headline, optionally enriched with fetched page metadata), analyzes
	// its cultural relevance and returns 3 post variations bridging it to
	// the client described by systemPrompt, written in language. The
	// response uses the same shape as GeneratePostIdeas so callers can
	// reuse the post-ideas UI.
	GenerateNewsjackIdeas(ctx context.Context, systemPrompt, trendInput, language string) (*PostIdeasResponse, error)
	// CritiqueDraft reviews a draft (text and/or image) strictly from the
	// perspective of the target audience described in clientProfile and
	// returns the critique written in language. draftImage, when non-empty,
	// is analyzed with the provider's vision capabilities.
	CritiqueDraft(ctx context.Context, clientProfile, draftText string, draftImage []byte, language string) (*DraftCritique, error)
	// RunVideoTask performs a generic completion for the Video Studio:
	// transcript translation, video understanding from a contact sheet,
	// and short ranking. Implementations may ignore Images.
	RunVideoTask(ctx context.Context, req VideoTaskRequest) (*VideoTaskResponse, error)
}
