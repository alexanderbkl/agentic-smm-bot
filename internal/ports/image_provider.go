package ports

import "context"

// ImageGenerationRequest carries everything an ImageProvider needs to turn
// a post draft's image prompt into an actual image.
type ImageGenerationRequest struct {
	Prompt string
	Lang   string
}

// GeneratedImageAsset is the raw output of an ImageProvider call, ready to
// be persisted to disk and sent back to the user.
type GeneratedImageAsset struct {
	Data        []byte
	ContentType string
	Extension   string
}

// ImageProvider is the hexagonal port for turning a text prompt into image
// bytes. Each concrete vendor (DALL-E, Midjourney, ...) implements this
// interface as its own adapter under internal/adapters/image.
type ImageProvider interface {
	// Name identifies the provider (e.g. "dalle", "midjourney"), used for
	// callback routing and persisted alongside the generated image.
	Name() string
	GenerateImage(ctx context.Context, req ImageGenerationRequest) (*GeneratedImageAsset, error)
}

// Provider name constants shared between the application layer (for
// building callback data/labels) and the internal/adapters/image adapters
// (for Name()), so both sides stay in sync without the application layer
// depending on the adapters package.
const (
	ImageProviderDALLE      = "dalle"
	ImageProviderMidjourney = "midjourney"
)
