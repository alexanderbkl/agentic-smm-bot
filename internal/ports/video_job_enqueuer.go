package ports

import "context"

// VideoJobEnqueuer durably schedules a Video Studio processing job. It is a
// narrow port so the application layer never imports River directly.
type VideoJobEnqueuer interface {
	EnqueueProcessVideoProject(ctx context.Context, projectID int64) error
}
