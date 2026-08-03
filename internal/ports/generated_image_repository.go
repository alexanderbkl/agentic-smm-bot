package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// GeneratedImageRepository persists images produced by an ImageProvider,
// keeping both the prompt text and the absolute on-disk file path so
// generated images can be listed, attached to a post, or deleted later.
type GeneratedImageRepository interface {
	Create(ctx context.Context, image *domain.GeneratedImage) error
	FindByID(ctx context.Context, id int64) (*domain.GeneratedImage, error)
	ListByClientID(ctx context.Context, clientID int64) ([]domain.GeneratedImage, error)
	// ListByPostDraftID returns every generated image attached to the given
	// post draft, so they can be shown/deleted alongside it.
	ListByPostDraftID(ctx context.Context, postDraftID int64) ([]domain.GeneratedImage, error)
	// AttachToPostDraft marks an image as saved and links it to the given
	// post draft.
	AttachToPostDraft(ctx context.Context, id int64, postDraftID int64) error
	Delete(ctx context.Context, id int64) error
}
