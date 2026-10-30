package ports

import (
	"context"
	"database/sql"
	"time"
)

// JobEnqueuer is the hexagonal port for durably scheduling background
// work, backed by a Postgres-persisted job queue (River) under
// internal/adapters/jobs. Keeping this port narrow (rather than exposing
// the River client directly) keeps River an implementation detail of the
// adapter layer.
type JobEnqueuer interface {
	// EnqueuePublishPost schedules a job to publish postDraftID at
	// scheduledAt, notifying chatID with the outcome. platform selects the
	// publisher (ports.PublisherInstagram/TikTok/LinkedIn); empty lets the
	// worker pick one from the client's connected accounts. tx must be the
	// same *sql.Tx used to persist the caller's own change (e.g. marking the
	// draft as scheduled), so the enqueue commits or rolls back alongside
	// it (transactional outbox pattern). It returns the enqueued job's ID.
	EnqueuePublishPost(ctx context.Context, tx *sql.Tx, postDraftID, chatID int64, platform string, scheduledAt time.Time) (jobID int64, err error)
}
