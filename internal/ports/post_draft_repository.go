package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

type PostDraftRepository interface {
	Create(ctx context.Context, draft *domain.PostDraft) error
	ListByClientID(ctx context.Context, clientID int64) ([]domain.PostDraft, error)
	// FindByID returns the post draft with the given ID, or
	// domain.ErrPostDraftNotFound if it doesn't exist.
	FindByID(ctx context.Context, id int64) (*domain.PostDraft, error)
	// Delete removes the post draft with the given ID.
	Delete(ctx context.Context, id int64) error
	// UpdateStatus sets the post draft's status (e.g. to
	// domain.PostDraftStatusPublished after a successful publish).
	UpdateStatus(ctx context.Context, id int64, status string) error
}
