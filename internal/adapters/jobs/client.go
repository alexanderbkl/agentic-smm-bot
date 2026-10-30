package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
)

// NewClient builds a River client backed by dbPool (the same *sql.DB gorm
// uses under the hood, obtained via gormDB.DB()) and worker registers
// worker as the handler for PublishPostArgs jobs on QueueDefault.
//
// The returned client must have Start called on it once (e.g. from
// cmd/bot/main.go) to begin polling for due jobs, and Stop called during
// graceful shutdown. Enqueueing jobs (river.Client.InsertTx) works even
// before Start is called, since inserts just write rows to the river_job
// table.
func NewClient(dbPool *sql.DB, worker *PublishPostWorker) (*river.Client[*sql.Tx], error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, worker)

	client, err := river.NewClient(riverdatabasesql.New(dbPool), &river.Config{
		Queues: map[string]river.QueueConfig{
			QueueDefault: {MaxWorkers: 5},
		},
		Workers: workers,
	})
	if err != nil {
		return nil, fmt.Errorf("create river client: %w", err)
	}

	return client, nil
}

// Enqueuer adapts a *river.Client[*sql.Tx] to ports.JobEnqueuer, so the
// application layer can enqueue publish jobs without importing River
// directly, keeping River an implementation detail of this adapter.
type Enqueuer struct {
	client *river.Client[*sql.Tx]
}

// NewEnqueuer wraps client so it satisfies ports.JobEnqueuer.
func NewEnqueuer(client *river.Client[*sql.Tx]) *Enqueuer {
	return &Enqueuer{client: client}
}

// EnqueuePublishPost inserts a publish_post job scheduled to run at
// scheduledAt, using tx so the insert commits atomically with whatever
// other change the caller is persisting in the same transaction.
func (e *Enqueuer) EnqueuePublishPost(ctx context.Context, tx *sql.Tx, postDraftID, chatID int64, platform string, scheduledAt time.Time) (int64, error) {
	result, err := e.client.InsertTx(ctx, tx, PublishPostArgs{
		PostDraftID: postDraftID,
		ChatID:      chatID,
		Platform:    platform,
	}, &river.InsertOpts{
		Queue:       QueueDefault,
		ScheduledAt: scheduledAt,
	})
	if err != nil {
		return 0, fmt.Errorf("insert publish_post job: %w", err)
	}
	return result.Job.ID, nil
}
