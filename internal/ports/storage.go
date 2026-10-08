package ports

import (
	"context"
	"time"
)

// ObjectStorage is the hexagonal port for uploading a locally generated
// image to a publicly reachable location. Meta's Graph API (and most
// third-party publishing APIs) can only fetch images over public HTTPS
// URLs, so generated images stored under IMAGES_STORAGE_DIR must be
// uploaded through this port before they can be handed to a
// SocialPublisher.
type ObjectStorage interface {
	// UploadPublic uploads data (named key, with the given contentType)
	// and returns a publicly accessible HTTPS URL for it.
	UploadPublic(ctx context.Context, key string, data []byte, contentType string) (publicURL string, err error)
	// PresignGetURL returns a temporary, publicly accessible presigned URL
	// for the already-uploaded object key, valid for ttl.
	PresignGetURL(ctx context.Context, key string, ttl time.Duration) (string, error)
}
