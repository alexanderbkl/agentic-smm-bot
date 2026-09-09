package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// GeneratedVideoRepository persists videos produced by a VideoProvider,
// keeping both the motion prompt text and the absolute on-disk file path so
// generated videos can be listed, attached to a post, or deleted later.
type GeneratedVideoRepository interface {
	Create(ctx context.Context, video *domain.GeneratedVideo) error
	FindByID(ctx context.Context, id int64) (*domain.GeneratedVideo, error)
	ListByClientID(ctx context.Context, clientID int64) ([]domain.GeneratedVideo, error)
	// ListByPostDraftID returns every generated video attached to the given
	// post draft, so they can be shown/deleted alongside it.
	ListByPostDraftID(ctx context.Context, postDraftID int64) ([]domain.GeneratedVideo, error)
	// AttachToPostDraft marks a video as saved and links it to the given
	// post draft.
	AttachToPostDraft(ctx context.Context, id int64, postDraftID int64) error
	// UpdateResult finalizes a row created up front in
	// domain.VideoStatusGenerating (see internal/adapters/httpapi, which
	// generates videos asynchronously and polls fal.ai internally so the
	// HTTP handler can return immediately), setting the resulting file
	// path, cost, and terminal status (domain.VideoStatusCached or
	// domain.VideoStatusFailed) once the VideoProvider call completes.
	UpdateResult(ctx context.Context, id int64, filePath string, costUSD *float64, status string) error
	Delete(ctx context.Context, id int64) error
}
