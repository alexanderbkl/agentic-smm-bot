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
	CostUSD     *float64
}

// ImageInput is a single source image handed to an ImageProvider's
// EditImage call, e.g. an example photo a user uploaded via Telegram.
type ImageInput struct {
	Data     []byte
	Filename string
}

// ImageEditRequest carries everything an ImageProvider needs to turn one or
// more source images plus an instruction prompt into a new/edited image.
// It backs two user-facing flows that share the same underlying vendor
// call (OpenAI's `images/edits` endpoint):
//
//   - "generate from examples": up to MaxEditImages reference photos plus a
//     prompt describing the final image to compose from them.
//   - "edit image": exactly one source photo plus a prompt describing what
//     to change.
type ImageEditRequest struct {
	Prompt string
	Lang   string
	Images []ImageInput
}

// MaxEditImages is the maximum number of source images accepted by
// EditImage, mirroring OpenAI's `images/edits` limit.
const MaxEditImages = 5

// ImageProvider is the hexagonal port for turning a text prompt (optionally
// together with one or more source images) into image bytes. Each concrete
// vendor (DALL-E, ...) implements this interface as its own adapter under
// internal/adapters/image.
type ImageProvider interface {
	// Name identifies the provider (e.g. "dalle"), used for
	// callback routing and persisted alongside the generated image.
	Name() string
	GenerateImage(ctx context.Context, req ImageGenerationRequest) (*GeneratedImageAsset, error)
	// EditImage generates a new image from one or more source images plus
	// a prompt, via OpenAI's `images/edits` endpoint. It's used both for
	// composing a final image out of up to 5 example images and for
	// editing a single image per a free-text instruction.
	EditImage(ctx context.Context, req ImageEditRequest) (*GeneratedImageAsset, error)
}

// Provider name constants shared between the application layer (for
// building callback data/labels) and the internal/adapters/image adapters
// (for Name()), so both sides stay in sync without the application layer
// depending on the adapters package.
const (
	ImageProviderDALLE      = "dalle"
	ImageProviderGemini     = "gemini"
	MediaProviderUserUpload = "user_upload"
)
