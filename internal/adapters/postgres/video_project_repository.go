package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/model"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/query"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
	"gorm.io/gorm"
)

// VideoProjectRepository persists Video Studio rows, encoding the pipeline
// artifacts as JSONB (transcript, translations, analysis, shorts, assets,
// metadata) so each stage can be checkpointed independently.
type VideoProjectRepository struct {
	q  *query.Query
	db *gorm.DB
}

func NewVideoProjectRepository(db *gorm.DB) *VideoProjectRepository {
	return &VideoProjectRepository{q: query.Use(db), db: db}
}

func (r *VideoProjectRepository) Create(ctx context.Context, project *domain.VideoProject) error {
	transcript, err := marshalJSON(project.Transcript, domain.VideoTranscript{})
	if err != nil {
		return fmt.Errorf("marshal video transcript: %w", err)
	}
	translations, err := marshalJSON(project.Translations, map[string][]domain.VideoTranscriptSegment{})
	if err != nil {
		return fmt.Errorf("marshal video translations: %w", err)
	}
	analysis, err := marshalJSON(project.Analysis, domain.VideoAnalysis{})
	if err != nil {
		return fmt.Errorf("marshal video analysis: %w", err)
	}
	shorts, err := marshalJSON(project.Shorts, []domain.VideoShort{})
	if err != nil {
		return fmt.Errorf("marshal video shorts: %w", err)
	}
	captions, err := marshalJSON(project.Captions, map[string]domain.VideoCaptionFile{})
	if err != nil {
		return fmt.Errorf("marshal video captions: %w", err)
	}
	assets, err := marshalJSON(project.Assets, domain.VideoProjectAssets{})
	if err != nil {
		return fmt.Errorf("marshal video assets: %w", err)
	}
	metadata, err := marshalJSON(videoProjectMetadata(project), map[string]any{})
	if err != nil {
		return fmt.Errorf("marshal video metadata: %w", err)
	}

	record := &model.VideoProject{
		UserID:          project.UserID,
		ClientID:        project.ClientID,
		Title:           project.Title,
		SourceFilename:  project.SourceFilename,
		SourcePath:      project.SourcePath,
		SourceSizeBytes: project.SourceSizeBytes,
		DurationSeconds: project.DurationSeconds,
		Width:           int32(project.Width),
		Height:          int32(project.Height),
		Status:          project.Status,
		Language:        project.Language,
		ErrorMessage:    project.ErrorMessage,
		Transcript:      transcript,
		Translations:    translations,
		Captions:        captions,
		Analysis:        analysis,
		Shorts:          shorts,
		Assets:          assets,
		Metadata:        metadata,
	}
	if err := r.q.VideoProject.WithContext(ctx).Create(record); err != nil {
		return fmt.Errorf("create video project: %w", err)
	}
	project.ID = record.ID
	project.CreatedAt = record.CreatedAt
	project.UpdatedAt = record.UpdatedAt
	return nil
}

func (r *VideoProjectRepository) FindByID(ctx context.Context, id int64) (*domain.VideoProject, error) {
	vp := r.q.VideoProject
	record, err := vp.WithContext(ctx).Where(vp.ID.Eq(id)).First()
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrVideoProjectNotFound
		}
		return nil, fmt.Errorf("find video project by id: %w", err)
	}
	project, err := toDomainVideoProject(record)
	if err != nil {
		return nil, err
	}
	if billing, ok := r.billingByIDs(ctx, []int64{record.ID})[record.ID]; ok {
		project.ChargedUSD = billing.chargedUSD
		project.RefundedAt = billing.refundedAt
	}
	return project, nil
}

func (r *VideoProjectRepository) ListByUserID(ctx context.Context, userID int64, clientID *int64, limit, offset int) ([]domain.VideoProject, int64, error) {
	vp := r.q.VideoProject
	do := vp.WithContext(ctx).Where(vp.UserID.Eq(userID))
	if clientID != nil {
		do = do.Where(vp.ClientID.Eq(*clientID))
	}
	total, err := do.Count()
	if err != nil {
		return nil, 0, fmt.Errorf("count video projects: %w", err)
	}
	records, err := do.Order(vp.CreatedAt.Desc(), vp.ID.Desc()).Limit(limit).Offset(offset).Find()
	if err != nil {
		return nil, 0, fmt.Errorf("list video projects: %w", err)
	}
	out := make([]domain.VideoProject, 0, len(records))
	ids := make([]int64, 0, len(records))
	for _, record := range records {
		project, err := toDomainVideoProject(record)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *project)
		ids = append(ids, project.ID)
	}
	billing := r.billingByIDs(ctx, ids)
	for i := range out {
		if charge, ok := billing[out[i].ID]; ok {
			out[i].ChargedUSD = charge.chargedUSD
			out[i].RefundedAt = charge.refundedAt
		}
	}
	return out, total, nil
}

// videoProjectBilling is the billing part of a project row.
type videoProjectBilling struct {
	chargedUSD float64
	refundedAt *time.Time
}

// billingByIDs reads the billing columns for the given projects. They were
// added with raw SQL (migration 000037) and are absent from the generated
// model, so they are fetched in one extra query per page rather than
// regenerating every row type.
func (r *VideoProjectRepository) billingByIDs(ctx context.Context, ids []int64) map[int64]videoProjectBilling {
	out := make(map[int64]videoProjectBilling, len(ids))
	if len(ids) == 0 {
		return out
	}
	var rows []struct {
		ID         int64      `gorm:"column:id"`
		ChargedUSD float64    `gorm:"column:charged_usd"`
		RefundedAt *time.Time `gorm:"column:refunded_at"`
	}
	err := r.db.WithContext(ctx).
		Raw("SELECT id, charged_usd, refunded_at FROM video_projects WHERE id IN (?)", ids).
		Scan(&rows).Error
	if err != nil {
		// Billing is display-only on this path: a failed read must not hide
		// the user's videos.
		log.Printf("read video project billing: %v", err)
		return out
	}
	for _, row := range rows {
		out[row.ID] = videoProjectBilling{chargedUSD: row.ChargedUSD, refundedAt: row.RefundedAt}
	}
	return out
}

// CountActive reports how many of the user's projects are still waiting to be
// processed. It backs the per-user queue cap so one person cannot occupy the
// single video worker for everyone else.
func (r *VideoProjectRepository) CountActive(ctx context.Context, userID int64) (int, error) {
	vp := r.q.VideoProject
	count, err := vp.WithContext(ctx).
		Where(vp.UserID.Eq(userID), vp.Status.In(
			domain.VideoProjectStatusUploaded,
			domain.VideoProjectStatusQueued,
			domain.VideoProjectStatusProcessing,
		)).
		Count()
	if err != nil {
		return 0, fmt.Errorf("count active video projects: %w", err)
	}
	return int(count), nil
}

// FailOrphaned marks projects failed when no live River job will ever finish
// them. This is the safety net for the case that produced a project stuck at
// "processing 25%" forever: the worker was OOM-killed, so no Go code ran to
// write a terminal status, and River had already discarded the job.
//
// A job counts as live while it is available, running, scheduled, pending or
// retryable; discarded/cancelled/completed rows are done.
func (r *VideoProjectRepository) FailOrphaned(ctx context.Context, message string) (int64, error) {
	result := r.q.VideoProject.WithContext(ctx).UnderlyingDB().Exec(`
		UPDATE video_projects p
		SET status = ?, error_message = ?, updated_at = now()
		WHERE p.deleted_at IS NULL
		  AND p.status IN (?, ?)
		  AND NOT EXISTS (
			SELECT 1 FROM river_job j
			WHERE j.kind = 'process_video_project'
			  AND (j.args->>'project_id')::bigint = p.id
			  AND j.state IN ('available', 'running', 'scheduled', 'pending', 'retryable')
		  )`,
		domain.VideoProjectStatusFailed, message,
		domain.VideoProjectStatusQueued, domain.VideoProjectStatusProcessing)
	if result.Error != nil {
		return 0, fmt.Errorf("fail orphaned video projects: %w", result.Error)
	}
	return result.RowsAffected, nil
}

// SetChargedAmount records what the project was billed, so a permanently
// failed run can be refunded exactly once.
func (r *VideoProjectRepository) SetChargedAmount(ctx context.Context, id int64, amountUSD float64) error {
	if amountUSD <= 0 {
		return nil
	}
	if err := r.db.WithContext(ctx).
		Exec("UPDATE video_projects SET charged_usd = ? WHERE id = ?", amountUSD, id).Error; err != nil {
		return fmt.Errorf("set video project charged amount: %w", err)
	}
	return nil
}

// ClaimRefund atomically marks the project refunded and returns the amount to
// credit. The WHERE clause makes a second call (job retry, duplicate failure)
// a no-op instead of a second refund.
func (r *VideoProjectRepository) ClaimRefund(ctx context.Context, id int64) (float64, bool, error) {
	var charged float64
	err := r.db.WithContext(ctx).Raw(
		`UPDATE video_projects SET refunded_at = now()
		 WHERE id = ? AND refunded_at IS NULL AND charged_usd > 0
		 RETURNING charged_usd`, id,
	).Row().Scan(&charged)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("claim video project refund: %w", err)
	}
	return charged, charged > 0, nil
}

func (r *VideoProjectRepository) UpdateStatus(ctx context.Context, id int64, status, errorMessage string) error {
	vp := r.q.VideoProject
	result, err := vp.WithContext(ctx).Where(vp.ID.Eq(id)).UpdateSimple(
		vp.Status.Value(status),
		vp.ErrorMessage.Value(errorMessage),
	)
	if err != nil {
		return fmt.Errorf("update video project status: %w", err)
	}
	return requireVideoProject(result.RowsAffected)
}

func (r *VideoProjectRepository) UpdateProbe(ctx context.Context, id int64, info *ports.VideoInfo) error {
	vp := r.q.VideoProject
	result, err := vp.WithContext(ctx).Where(vp.ID.Eq(id)).UpdateSimple(
		vp.DurationSeconds.Value(info.Duration),
		vp.Width.Value(int32(info.Width)),
		vp.Height.Value(int32(info.Height)),
	)
	if err != nil {
		return fmt.Errorf("update video project probe: %w", err)
	}
	return requireVideoProject(result.RowsAffected)
}

func (r *VideoProjectRepository) UpdateTranscript(ctx context.Context, id int64, language string, transcript domain.VideoTranscript) error {
	encoded, err := marshalJSON(transcript, domain.VideoTranscript{})
	if err != nil {
		return fmt.Errorf("marshal video transcript: %w", err)
	}
	vp := r.q.VideoProject
	result, err := vp.WithContext(ctx).Where(vp.ID.Eq(id)).UpdateSimple(
		vp.Language.Value(language),
		vp.Transcript.Value(encoded),
	)
	if err != nil {
		return fmt.Errorf("update video project transcript: %w", err)
	}
	return requireVideoProject(result.RowsAffected)
}

func (r *VideoProjectRepository) UpdateTranslations(ctx context.Context, id int64, translations map[string][]domain.VideoTranscriptSegment, captions map[string]domain.VideoCaptionFile) error {
	encoded, err := marshalJSON(translations, map[string][]domain.VideoTranscriptSegment{})
	if err != nil {
		return fmt.Errorf("marshal video translations: %w", err)
	}
	encodedCaptions, err := marshalJSON(captions, map[string]domain.VideoCaptionFile{})
	if err != nil {
		return fmt.Errorf("marshal video captions: %w", err)
	}
	vp := r.q.VideoProject
	result, err := vp.WithContext(ctx).Where(vp.ID.Eq(id)).UpdateSimple(
		vp.Translations.Value(encoded),
		vp.Captions.Value(encodedCaptions),
	)
	if err != nil {
		return fmt.Errorf("update video project translations: %w", err)
	}
	return requireVideoProject(result.RowsAffected)
}

func (r *VideoProjectRepository) UpdateAnalysis(ctx context.Context, id int64, analysis domain.VideoAnalysis) error {
	encoded, err := marshalJSON(analysis, domain.VideoAnalysis{})
	if err != nil {
		return fmt.Errorf("marshal video analysis: %w", err)
	}
	vp := r.q.VideoProject
	result, err := vp.WithContext(ctx).Where(vp.ID.Eq(id)).UpdateSimple(
		vp.Analysis.Value(encoded),
	)
	if err != nil {
		return fmt.Errorf("update video project analysis: %w", err)
	}
	return requireVideoProject(result.RowsAffected)
}

func (r *VideoProjectRepository) UpdateShorts(ctx context.Context, id int64, shorts []domain.VideoShort) error {
	encoded, err := marshalJSON(shorts, []domain.VideoShort{})
	if err != nil {
		return fmt.Errorf("marshal video shorts: %w", err)
	}
	vp := r.q.VideoProject
	result, err := vp.WithContext(ctx).Where(vp.ID.Eq(id)).UpdateSimple(
		vp.Shorts.Value(encoded),
	)
	if err != nil {
		return fmt.Errorf("update video project shorts: %w", err)
	}
	return requireVideoProject(result.RowsAffected)
}

func (r *VideoProjectRepository) UpdateAssets(ctx context.Context, id int64, assets domain.VideoProjectAssets) error {
	encoded, err := marshalJSON(assets, domain.VideoProjectAssets{})
	if err != nil {
		return fmt.Errorf("marshal video assets: %w", err)
	}
	vp := r.q.VideoProject
	result, err := vp.WithContext(ctx).Where(vp.ID.Eq(id)).UpdateSimple(
		vp.Assets.Value(encoded),
	)
	if err != nil {
		return fmt.Errorf("update video project assets: %w", err)
	}
	return requireVideoProject(result.RowsAffected)
}

// UpdateMetadata merges metadata into the stored object with a JSONB ||,
// so keys written at creation (shorts_options) or by UpdateProgress survive.
func (r *VideoProjectRepository) UpdateMetadata(ctx context.Context, id int64, metadata map[string]any) error {
	encoded, err := marshalJSON(metadata, map[string]any{})
	if err != nil {
		return fmt.Errorf("marshal video metadata: %w", err)
	}
	result := r.q.VideoProject.WithContext(ctx).UnderlyingDB().Exec(`
		UPDATE video_projects
		SET metadata = metadata || ?::jsonb,
		    updated_at = now()
		WHERE id = ? AND deleted_at IS NULL`, encoded, id)
	if result.Error != nil {
		return fmt.Errorf("update video project metadata: %w", result.Error)
	}
	return requireVideoProject(result.RowsAffected)
}

// UpdateProgress merges progress/stage into metadata with a JSONB ||, so the
// translation_errors key written elsewhere in the pipeline is preserved.
func (r *VideoProjectRepository) UpdateProgress(ctx context.Context, id int64, progress int, stage string) error {
	result := r.q.VideoProject.WithContext(ctx).UnderlyingDB().Exec(`
		UPDATE video_projects
		SET metadata = metadata || jsonb_build_object('progress', ?::int, 'stage', ?::text),
		    updated_at = now()
		WHERE id = ? AND deleted_at IS NULL`, progress, stage, id)
	if result.Error != nil {
		return fmt.Errorf("update video progress: %w", result.Error)
	}
	return requireVideoProject(result.RowsAffected)
}

func (r *VideoProjectRepository) UpdateTitle(ctx context.Context, id int64, title string) error {
	vp := r.q.VideoProject
	result, err := vp.WithContext(ctx).Where(vp.ID.Eq(id)).UpdateSimple(
		vp.Title.Value(title),
	)
	if err != nil {
		return fmt.Errorf("update video project title: %w", err)
	}
	return requireVideoProject(result.RowsAffected)
}

func (r *VideoProjectRepository) Delete(ctx context.Context, id int64) error {
	vp := r.q.VideoProject
	if _, err := vp.WithContext(ctx).Where(vp.ID.Eq(id)).Delete(); err != nil {
		return fmt.Errorf("delete video project: %w", err)
	}
	return nil
}

func requireVideoProject(rowsAffected int64) error {
	if rowsAffected == 0 {
		return domain.ErrVideoProjectNotFound
	}
	return nil
}

func marshalJSON[T any](value T, zero T) (string, error) {
	// Treat empty maps/slices as zero so the column falls back to its
	// JSON default instead of storing null.
	b, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	if string(b) == "null" {
		b, err = json.Marshal(zero)
		if err != nil {
			return "", err
		}
	}
	return string(b), nil
}

func toDomainVideoProject(record *model.VideoProject) (*domain.VideoProject, error) {
	var transcript domain.VideoTranscript
	if record.Transcript != "" {
		if err := json.Unmarshal([]byte(record.Transcript), &transcript); err != nil {
			return nil, fmt.Errorf("unmarshal video transcript: %w", err)
		}
	}
	translations := map[string][]domain.VideoTranscriptSegment{}
	if record.Translations != "" {
		if err := json.Unmarshal([]byte(record.Translations), &translations); err != nil {
			return nil, fmt.Errorf("unmarshal video translations: %w", err)
		}
	}
	var analysis domain.VideoAnalysis
	if record.Analysis != "" {
		if err := json.Unmarshal([]byte(record.Analysis), &analysis); err != nil {
			return nil, fmt.Errorf("unmarshal video analysis: %w", err)
		}
	}
	shorts := []domain.VideoShort{}
	if record.Shorts != "" {
		if err := json.Unmarshal([]byte(record.Shorts), &shorts); err != nil {
			return nil, fmt.Errorf("unmarshal video shorts: %w", err)
		}
	}
	var assets domain.VideoProjectAssets
	if record.Assets != "" {
		if err := json.Unmarshal([]byte(record.Assets), &assets); err != nil {
			return nil, fmt.Errorf("unmarshal video assets: %w", err)
		}
	}
	metadata := map[string]any{}
	if record.Metadata != "" {
		if err := json.Unmarshal([]byte(record.Metadata), &metadata); err != nil {
			return nil, fmt.Errorf("unmarshal video metadata: %w", err)
		}
	}
	captions := map[string]domain.VideoCaptionFile{}
	if record.Captions != "" {
		if err := json.Unmarshal([]byte(record.Captions), &captions); err != nil {
			return nil, fmt.Errorf("unmarshal video captions: %w", err)
		}
	}

	return &domain.VideoProject{
		ID:              record.ID,
		UserID:          record.UserID,
		ClientID:        record.ClientID,
		Title:           record.Title,
		SourceFilename:  record.SourceFilename,
		SourcePath:      record.SourcePath,
		SourceSizeBytes: record.SourceSizeBytes,
		DurationSeconds: record.DurationSeconds,
		Width:           int(record.Width),
		Height:          int(record.Height),
		Status:          record.Status,
		Language:        record.Language,
		ErrorMessage:    record.ErrorMessage,
		Transcript:      transcript,
		Translations:    translations,
		Captions:        captions,
		Analysis:        analysis,
		Shorts:          shorts,
		Assets:          assets,
		ShortsOptions:   shortsOptionsFromMetadata(metadata),
		Metadata:        metadata,
		CreatedAt:       record.CreatedAt,
		UpdatedAt:       record.UpdatedAt,
	}, nil
}

const shortsOptionsMetadataKey = "shorts_options"

// videoProjectMetadata returns the metadata to store for a new project,
// including the typed ShortsOptions.
func videoProjectMetadata(project *domain.VideoProject) map[string]any {
	metadata := make(map[string]any, len(project.Metadata)+1)
	for key, value := range project.Metadata {
		metadata[key] = value
	}
	options := project.ShortsOptions.Normalized()
	metadata[shortsOptionsMetadataKey] = map[string]any{"length": options.Length, "count": options.Count}
	return metadata
}

func shortsOptionsFromMetadata(metadata map[string]any) domain.VideoShortsOptions {
	var options domain.VideoShortsOptions
	if raw, ok := metadata[shortsOptionsMetadataKey]; ok {
		if encoded, err := json.Marshal(raw); err == nil {
			_ = json.Unmarshal(encoded, &options)
		}
	}
	return options.Normalized()
}
