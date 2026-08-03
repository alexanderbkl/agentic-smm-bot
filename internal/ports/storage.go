package ports

import "context"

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
}
