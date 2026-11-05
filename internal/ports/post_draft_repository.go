package ports

import (
	"context"
	"database/sql"
	"time"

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
	// UpdateContent overwrites the draft's copy: the generic and
	// per-platform captions and the hashtags.
	UpdateContent(ctx context.Context, id int64, caption, captionInstagram, captionTikTok, captionLinkedIn, hashtags string) error
	// Schedule transactionally marks the draft as
	// domain.PostDraftStatusScheduled, records when it should be
	// published and which chat to notify, and enqueues a background job
	// to publish it via enqueue. enqueue is called with the same
	// transaction used to persist the draft's scheduling fields, so the
	// draft update and the job enqueue commit or roll back together
	// (transactional outbox pattern): if enqueue returns an error, no
	// change is persisted.
	Schedule(ctx context.Context, id int64, scheduledAt time.Time, chatID int64, enqueue func(ctx context.Context, tx *sql.Tx) (jobID int64, err error)) error
}
