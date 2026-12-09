package ports

import (
	"context"
	"errors"
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// PublishOptions carries everything a SocialPublisher needs to publish a
// single post: a publicly reachable image or video URL (Meta's Graph API
// cannot fetch local file paths) and the caption text to attach to it.
//
// Exactly one of ImageURL/VideoURL is expected to be set: when VideoURL is
// present, the publisher must publish it as an Instagram Reel (Meta's Graph
// API requires REELS media for video content) rather than an image post.
type PublishOptions struct {
	ImageURL string
	// VideoURL, when set, publishes the post as an Instagram Reel instead
	// of an image post.
	VideoURL string
	// VideoData is the video's raw bytes, when the caller already has them.
	// Publishers that support direct upload (TikTok's FILE_UPLOAD source) use
	// it and ignore VideoURL, which avoids the URL-ownership verification
	// TikTok applies to PULL_FROM_URL on unverified domains. Instagram still
	// needs a public URL and ignores this field.
	VideoData []byte
	Caption   string
}

// PrivateVisibilityError reports that a post WAS created, but only at a
// restricted visibility the account owner has to change by hand. It is not a
// failure: the caller should keep the post marked as published and tell the
// user what actually happened, because "published" on its own is a lie when
// only the author can see it.
type PrivateVisibilityError struct {
	// Platform is the human name of the network ("TikTok").
	Platform string
	// Visibility is the level the post ended up at ("SELF_ONLY").
	Visibility string
}

func (e *PrivateVisibilityError) Error() string {
	return fmt.Sprintf("%s published the post as %s only", e.Platform, e.Visibility)
}

// SocialPublisher is the hexagonal port for publishing a generated post to
// a social platform on behalf of a client. Each concrete platform (Meta's
// Instagram Graph API, TikTok's Content Posting API, ...) implements this
// interface as its own adapter under internal/adapters/publisher, keeping
// the domain/application layers decoupled from any vendor SDK.
type SocialPublisher interface {
	// PublishPost publishes opts to the given client's account, returning
	// the platform's identifier for the created post.
	PublishPost(ctx context.Context, client *domain.Client, opts PublishOptions) (publishedMediaID string, err error)
}

// Publisher platform name constants shared between the application layer
// (for selecting which configured SocialPublisher to use/building
// callback data) and cmd/bot/main.go (for wiring up the
// map[string]SocialPublisher passed to application.NewBotUseCase).
const (
	PublisherInstagram = "instagram"
	PublisherTikTok    = "tiktok"
	PublisherLinkedIn  = "linkedin"
)

// ErrPublisherAuthExpired indicates the publisher's access token is invalid or
// expired and the user must reconnect the account.
var ErrPublisherAuthExpired = errors.New("publisher access token invalid or expired")

// PlatformLabel returns the user-facing name of a publisher platform,
// defaulting to Instagram for empty/unknown values (legacy jobs).
func PlatformLabel(platform string) string {
	switch platform {
	case PublisherTikTok:
		return "TikTok"
	case PublisherLinkedIn:
		return "LinkedIn"
	default:
		return "Instagram"
	}
}
