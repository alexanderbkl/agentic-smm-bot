package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/model"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/query"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gen/field"
	"gorm.io/gorm"
)

// GeneratedVideoRepository persists domain.GeneratedVideo rows directly via
// gorm's naming convention (struct fields map to snake_case columns),
// mirroring GeneratedImageRepository.
type GeneratedVideoRepository struct {
	q  *query.Query
	db *gorm.DB
}

func NewGeneratedVideoRepository(db *gorm.DB) *GeneratedVideoRepository {
	return &GeneratedVideoRepository{q: query.Use(db), db: db}
}

func (r *GeneratedVideoRepository) Create(ctx context.Context, video *domain.GeneratedVideo) error {
	gv := r.q.GeneratedVideo
	record := &model.GeneratedVideo{
		ClientID:         video.ClientID,
		UserID:           video.UserID,
		PostDraftID:      video.PostDraftID,
		GeneratedImageID: video.GeneratedImageID,
		VariationIndex:   int32(video.VariationIndex),
		Provider:         video.Provider,
		Prompt:           video.Prompt,
		FilePath:         video.FilePath,
		CostUsd:          video.CostUSD,
		Status:           video.Status,
	}

	if err := gv.WithContext(ctx).Create(record); err != nil {
		return fmt.Errorf("create generated video: %w", err)
	}

	*video = *toDomainGeneratedVideo(record)
	return recordUsage(ctx, r.db, record.UserID, domain.UsageKindVideo, record.Provider, record.CostUsd)
}

func (r *GeneratedVideoRepository) FindByID(ctx context.Context, id int64) (*domain.GeneratedVideo, error) {
	gv := r.q.GeneratedVideo
	found, err := gv.WithContext(ctx).Where(gv.ID.Eq(id)).First()
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrGeneratedVideoNotFound
		}
		return nil, fmt.Errorf("find generated video by id: %w", err)
	}
	return toDomainGeneratedVideo(found), nil
}

func (r *GeneratedVideoRepository) ListByClientID(ctx context.Context, clientID int64) ([]domain.GeneratedVideo, error) {
	gv := r.q.GeneratedVideo
	found, err := gv.WithContext(ctx).Where(gv.ClientID.Eq(clientID)).Order(gv.CreatedAt.Desc()).Find()
	if err != nil {
		return nil, fmt.Errorf("list generated videos by client id: %w", err)
	}

	generatedVideos := make([]domain.GeneratedVideo, 0, len(found))
	for _, record := range found {
		generatedVideos = append(generatedVideos, *toDomainGeneratedVideo(record))
	}
	return generatedVideos, nil
}

func (r *GeneratedVideoRepository) ListByPostDraftID(ctx context.Context, postDraftID int64) ([]domain.GeneratedVideo, error) {
	gv := r.q.GeneratedVideo
	found, err := gv.WithContext(ctx).Where(gv.PostDraftID.Eq(postDraftID)).Order(gv.CreatedAt.Desc()).Find()
	if err != nil {
		return nil, fmt.Errorf("list generated videos by post draft id: %w", err)
	}

	generatedVideos := make([]domain.GeneratedVideo, 0, len(found))
	for _, record := range found {
		generatedVideos = append(generatedVideos, *toDomainGeneratedVideo(record))
	}
	return generatedVideos, nil
}

func (r *GeneratedVideoRepository) AttachToPostDraft(ctx context.Context, id int64, postDraftID int64) error {
	gv := r.q.GeneratedVideo
	result, err := gv.WithContext(ctx).Where(gv.ID.Eq(id)).UpdateSimple(
		gv.PostDraftID.Value(postDraftID),
		gv.Status.Value(domain.VideoStatusSaved),
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return domain.ErrPostDraftNotFound
		}
		return fmt.Errorf("attach generated video to post draft: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrGeneratedVideoNotFound
	}
	return nil
}

func (r *GeneratedVideoRepository) UpdateResult(ctx context.Context, id int64, filePath string, costUSD *float64, status string) error {
	gv := r.q.GeneratedVideo
	assigns := []field.AssignExpr{
		gv.FilePath.Value(filePath),
		gv.Status.Value(status),
	}
	if costUSD != nil {
		assigns = append(assigns, gv.CostUsd.Value(*costUSD))
	} else {
		assigns = append(assigns, gv.CostUsd.Null())
	}

	result, err := gv.WithContext(ctx).Where(gv.ID.Eq(id)).UpdateSimple(assigns...)
	if err != nil {
		return fmt.Errorf("update generated video result: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrGeneratedVideoNotFound
	}
	if costUSD == nil {
		return nil
	}
	row, err := gv.WithContext(ctx).Where(gv.ID.Eq(id)).First()
	if err != nil {
		return fmt.Errorf("load generated video for usage: %w", err)
	}
	return recordUsage(ctx, r.db, row.UserID, domain.UsageKindVideo, row.Provider, costUSD)
}

func (r *GeneratedVideoRepository) Delete(ctx context.Context, id int64) error {
	gv := r.q.GeneratedVideo
	if _, err := gv.WithContext(ctx).Where(gv.ID.Eq(id)).Delete(); err != nil {
		return fmt.Errorf("delete generated video: %w", err)
	}
	return nil
}

func toDomainGeneratedVideo(record *model.GeneratedVideo) *domain.GeneratedVideo {
	return &domain.GeneratedVideo{
		ID:               record.ID,
		ClientID:         record.ClientID,
		UserID:           record.UserID,
		PostDraftID:      record.PostDraftID,
		GeneratedImageID: record.GeneratedImageID,
		VariationIndex:   int(record.VariationIndex),
		Provider:         record.Provider,
		Prompt:           record.Prompt,
		FilePath:         record.FilePath,
		CostUSD:          record.CostUsd,
		Status:           record.Status,
	}
}
