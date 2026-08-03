package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// PublishOptions carries everything a SocialPublisher needs to publish a
// single post: a publicly reachable image URL (Meta's Graph API cannot
// fetch local file paths) and the caption text to attach to it.
type PublishOptions struct {
	ImageURL string
	Caption  string
}

// SocialPublisher is the hexagonal port for publishing a generated post to
// a social platform on behalf of a client. Each concrete platform (Meta's
// Instagram Graph API, ...) implements this interface as its own adapter
// under internal/adapters/publisher, keeping the domain/application layers
// decoupled from any vendor SDK.
type SocialPublisher interface {
	// PublishPost publishes opts to the given client's account, returning
	// the platform's identifier for the created post.
	PublishPost(ctx context.Context, client *domain.Client, opts PublishOptions) (publishedMediaID string, err error)
}
