package ports

import "context"

// VideoGenerationRequest carries everything a VideoProvider needs to turn a
// previously generated image into a short motion video (image-to-video).
type VideoGenerationRequest struct {
	// Prompt describes the desired camera/environmental motion (not the
	// scene content itself, which is already baked into ImageURL).
	Prompt string
	// NegativePrompt describes what to avoid in motion generation.
	NegativePrompt string
	// ImageURL must be a publicly reachable HTTPS URL: fal.ai's queue API
	// fetches the source image itself, it cannot accept local file paths
	// or raw bytes.
	ImageURL string
	Lang     string
}

// GeneratedVideoAsset is the raw output of a VideoProvider call, ready to
// be persisted to disk and sent back to the user.
type GeneratedVideoAsset struct {
	Data        []byte
	ContentType string
	Extension   string
	CostUSD     *float64
}

// VideoProvider is the hexagonal port for turning a source image plus a
// motion prompt into video bytes. Each concrete vendor (Wan 2.5, Kling,
// ...) implements this interface as its own adapter under
// internal/adapters/video.
type VideoProvider interface {
	// Name identifies the provider (e.g. "wan25"), used for callback
	// routing and persisted alongside the generated video.
	Name() string
	GenerateVideo(ctx context.Context, req VideoGenerationRequest) (*GeneratedVideoAsset, error)
}

// Provider name constants shared between the application layer (for
// building callback data/labels) and the internal/adapters/video adapters
// (for Name()), so both sides stay in sync without the application layer
// depending on the adapters package.
const (
	VideoProviderWan25 = "wan25"
)

// DefaultMotionPrompt is the generic camera/environmental motion prompt
// used when generating a video from a wizard-produced image. Per fal.ai's
// Wan 2.5 image-to-video guidance, motion prompts should describe subtle
// camera/environmental movement (not the scene content, which the source
// image already fixes) to avoid AI motion artifacts.
const DefaultMotionPrompt = "Slow cinematic push-in camera movement, subtle natural environmental motion, gentle atmospheric particles, soft ambient lighting shifts, subject maintaining pose with minor fabric or hair movement, high temporal consistency, smooth 30fps motion"
