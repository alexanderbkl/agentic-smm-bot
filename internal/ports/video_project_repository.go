package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// VideoProjectRepository persists Video Studio projects and their pipeline
// artifacts. Updates are intentionally granular so a long-running job can
// checkpoint each stage (transcript, translations, analysis, shorts) and the
// web UI can poll meaningful progress.
type VideoProjectRepository interface {
	Create(ctx context.Context, project *domain.VideoProject) error
	FindByID(ctx context.Context, id int64) (*domain.VideoProject, error)
	// ListByUserID returns the user's projects, newest first, optionally
	// filtered by client ID (nil means all clients).
	ListByUserID(ctx context.Context, userID int64, clientID *int64, limit, offset int) ([]domain.VideoProject, int64, error)
	// CountActive returns how many projects are uploaded/queued/processing
	// for a user, so the application can cap their queue depth.
	CountActive(ctx context.Context, userID int64) (int, error)
	// FailOrphaned marks queued/processing projects failed when no live
	// River job remains to finish them, and returns how many it changed.
	FailOrphaned(ctx context.Context, message string) (int64, error)
	UpdateStatus(ctx context.Context, id int64, status, errorMessage string) error
	// SetChargedAmount records what the project was billed, so a failed run
	// can be refunded exactly once.
	SetChargedAmount(ctx context.Context, id int64, amountUSD float64) error
	// ClaimRefund marks the project refunded and returns the amount to
	// credit. ok is false when nothing was charged or it was already
	// refunded, which makes refunding idempotent across job retries.
	ClaimRefund(ctx context.Context, id int64) (amountUSD float64, ok bool, err error)
	UpdateProbe(ctx context.Context, id int64, info *VideoInfo) error
	UpdateTranscript(ctx context.Context, id int64, language string, transcript domain.VideoTranscript) error
	UpdateTranslations(ctx context.Context, id int64, translations map[string][]domain.VideoTranscriptSegment, captions map[string]domain.VideoCaptionFile) error
	UpdateAnalysis(ctx context.Context, id int64, analysis domain.VideoAnalysis) error
	UpdateShorts(ctx context.Context, id int64, shorts []domain.VideoShort) error
	UpdateAssets(ctx context.Context, id int64, assets domain.VideoProjectAssets) error
	// UpdateProgress records coarse pipeline progress (0-100) plus a
	// human-readable stage, merged into metadata so other keys survive.
	UpdateProgress(ctx context.Context, id int64, progress int, stage string) error
	// UpdateMetadata merges keys into metadata; existing keys not present
	// in metadata are kept.
	UpdateMetadata(ctx context.Context, id int64, metadata map[string]any) error
	UpdateTitle(ctx context.Context, id int64, title string) error
	Delete(ctx context.Context, id int64) error
}
