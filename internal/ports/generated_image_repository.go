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
	// UpdateResult finalizes a row created up front in
	// domain.ImageStatusGenerating (see internal/adapters/httpapi, which
	// generates images asynchronously so the HTTP handler can return
	// immediately), setting the resulting file path, cost, and terminal
	// status (domain.ImageStatusCached or domain.ImageStatusFailed) once
	// the ImageProvider call completes.
	UpdateResult(ctx context.Context, id int64, filePath string, costUSD *float64, status string) error
	Delete(ctx context.Context, id int64) error
}
