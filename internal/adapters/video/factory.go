package video

import "github.com/alexanderbkl/agentic-smm-bot/internal/ports"

// NewVideoProviders wires up every supported ports.VideoProvider adapter,
// keyed by provider name, mirroring internal/adapters/image's
// NewImageProviders. Multiple providers (Wan 2.5, Kling, ...) are kept
// available simultaneously so the user can pick per-tap which one to use
// when turning a generated image into a video.
func NewVideoProviders(objectStorage ports.ObjectStorage) map[string]ports.VideoProvider {
	return map[string]ports.VideoProvider{
		ports.VideoProviderWan25: NewFalWan25Provider(objectStorage),
		ports.VideoProviderXAI:   NewXAIVideoProvider(objectStorage),
	}
}
