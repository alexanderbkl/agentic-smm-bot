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
	UpdateStatus(ctx context.Context, id int64, status, errorMessage string) error
	UpdateProbe(ctx context.Context, id int64, info *VideoInfo) error
	UpdateTranscript(ctx context.Context, id int64, language string, transcript domain.VideoTranscript) error
	UpdateTranslations(ctx context.Context, id int64, translations map[string][]domain.VideoTranscriptSegment, captions map[string]domain.VideoCaptionFile) error
	UpdateAnalysis(ctx context.Context, id int64, analysis domain.VideoAnalysis) error
	UpdateShorts(ctx context.Context, id int64, shorts []domain.VideoShort) error
	UpdateAssets(ctx context.Context, id int64, assets domain.VideoProjectAssets) error
	UpdateMetadata(ctx context.Context, id int64, metadata map[string]any) error
	UpdateTitle(ctx context.Context, id int64, title string) error
	Delete(ctx context.Context, id int64) error
}
