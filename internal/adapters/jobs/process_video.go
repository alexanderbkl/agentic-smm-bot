package jobs

import (
	"context"
	"fmt"

	"github.com/riverqueue/river"
)

// QueueVideo is the dedicated River queue for CPU-heavy Video Studio jobs.
// It runs with a single worker so two whisper/ffmpeg pipelines never compete
// for the same four cores.
const QueueVideo = "video"

// ProcessVideoArgs identifies the video project to process.
type ProcessVideoArgs struct {
	ProjectID int64 `json:"project_id"`
}

func (ProcessVideoArgs) Kind() string { return "process_video_project" }

// InsertOpts routes the job to QueueVideo and allows two attempts so a
// transient provider/transcription error can recover without retrying a
// deterministically broken file forever.
func (ProcessVideoArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueVideo, MaxAttempts: 2}
}

// ProcessVideoWorker delegates to the VideoStudio pipeline. Processing runs
// in cmd/webapi only (the bot enqueues jobs but does not register this
// worker) so a single host never executes two video pipelines at once.
type ProcessVideoWorker struct {
	river.WorkerDefaults[ProcessVideoArgs]

	// Process is application.VideoStudio.ProcessProject, injected as a
	// function to keep this adapter free of an application import cycle
	// and to make the worker trivial to test.
	Process func(ctx context.Context, projectID int64, finalAttempt bool) error
}

func (w *ProcessVideoWorker) Work(ctx context.Context, job *river.Job[ProcessVideoArgs]) error {
	if w.Process == nil {
		return fmt.Errorf("video worker is not configured")
	}
	// River retries a failed job; the last attempt is where a failure is
	// permanent, so the studio refunds the charge there.
	return w.Process(ctx, job.Args.ProjectID, job.Attempt >= job.MaxAttempts)
}
