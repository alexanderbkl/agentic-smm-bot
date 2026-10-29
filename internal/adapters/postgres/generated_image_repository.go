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

// GeneratedImageRepository persists domain.GeneratedImage rows directly via
// gorm's naming convention (struct fields map to snake_case columns),
// mirroring PostDraftRepository rather than the gorm/gen generated query
// package.
type GeneratedImageRepository struct {
	q  *query.Query
	db *gorm.DB
}

func NewGeneratedImageRepository(db *gorm.DB) *GeneratedImageRepository {
	return &GeneratedImageRepository{q: query.Use(db), db: db}
}

func (r *GeneratedImageRepository) Create(ctx context.Context, image *domain.GeneratedImage) error {
	gi := r.q.GeneratedImage
	record := &model.GeneratedImage{
		ClientID:       image.ClientID,
		UserID:         image.UserID,
		PostDraftID:    image.PostDraftID,
		VariationIndex: int32(image.VariationIndex),
		Provider:       image.Provider,
		Prompt:         image.Prompt,
		FilePath:       image.FilePath,
		CostUsd:        image.CostUSD,
		Status:         image.Status,
	}

	if err := gi.WithContext(ctx).Create(record); err != nil {
		return fmt.Errorf("create generated image: %w", err)
	}

	*image = *toDomainGeneratedImage(record)
	return recordUsage(ctx, r.db, record.UserID, domain.UsageKindImage, record.Provider, record.CostUsd)
}

func (r *GeneratedImageRepository) FindByID(ctx context.Context, id int64) (*domain.GeneratedImage, error) {
	gi := r.q.GeneratedImage
	found, err := gi.WithContext(ctx).Where(gi.ID.Eq(id)).First()
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrGeneratedImageNotFound
		}
		return nil, fmt.Errorf("find generated image by id: %w", err)
	}
	return toDomainGeneratedImage(found), nil
}

func (r *GeneratedImageRepository) ListByClientID(ctx context.Context, clientID int64) ([]domain.GeneratedImage, error) {
	gi := r.q.GeneratedImage
	found, err := gi.WithContext(ctx).Where(gi.ClientID.Eq(clientID)).Order(gi.CreatedAt.Desc()).Find()
	if err != nil {
		return nil, fmt.Errorf("list generated images by client id: %w", err)
	}

	generatedImages := make([]domain.GeneratedImage, 0, len(found))
	for _, record := range found {
		generatedImages = append(generatedImages, *toDomainGeneratedImage(record))
	}
	return generatedImages, nil
}

func (r *GeneratedImageRepository) ListByPostDraftID(ctx context.Context, postDraftID int64) ([]domain.GeneratedImage, error) {
	gi := r.q.GeneratedImage
	found, err := gi.WithContext(ctx).Where(gi.PostDraftID.Eq(postDraftID)).Order(gi.CreatedAt.Desc()).Find()
	if err != nil {
		return nil, fmt.Errorf("list generated images by post draft id: %w", err)
	}

	generatedImages := make([]domain.GeneratedImage, 0, len(found))
	for _, record := range found {
		generatedImages = append(generatedImages, *toDomainGeneratedImage(record))
	}
	return generatedImages, nil
}

func (r *GeneratedImageRepository) AttachToPostDraft(ctx context.Context, id int64, postDraftID int64) error {
	gi := r.q.GeneratedImage
	result, err := gi.WithContext(ctx).Where(gi.ID.Eq(id)).UpdateSimple(
		gi.PostDraftID.Value(postDraftID),
		gi.Status.Value(domain.ImageStatusSaved),
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return domain.ErrPostDraftNotFound
		}
		return fmt.Errorf("attach generated image to post draft: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrGeneratedImageNotFound
	}
	return nil
}

func (r *GeneratedImageRepository) UpdateResult(ctx context.Context, id int64, filePath string, costUSD *float64, status string) error {
	gi := r.q.GeneratedImage
	assigns := []field.AssignExpr{
		gi.FilePath.Value(filePath),
		gi.Status.Value(status),
	}
	if costUSD != nil {
		assigns = append(assigns, gi.CostUsd.Value(*costUSD))
	} else {
		assigns = append(assigns, gi.CostUsd.Null())
	}

	result, err := gi.WithContext(ctx).Where(gi.ID.Eq(id)).UpdateSimple(assigns...)
	if err != nil {
		return fmt.Errorf("update generated image result: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrGeneratedImageNotFound
	}
	if costUSD == nil {
		return nil
	}
	row, err := gi.WithContext(ctx).Where(gi.ID.Eq(id)).First()
	if err != nil {
		return fmt.Errorf("load generated image for usage: %w", err)
	}
	return recordUsage(ctx, r.db, row.UserID, domain.UsageKindImage, row.Provider, costUSD)
}

func (r *GeneratedImageRepository) Delete(ctx context.Context, id int64) error {
	gi := r.q.GeneratedImage
	if _, err := gi.WithContext(ctx).Where(gi.ID.Eq(id)).Delete(); err != nil {
		return fmt.Errorf("delete generated image: %w", err)
	}
	return nil

}

func toDomainGeneratedImage(record *model.GeneratedImage) *domain.GeneratedImage {
	return &domain.GeneratedImage{
		ID:             record.ID,
		ClientID:       record.ClientID,
		UserID:         record.UserID,
		PostDraftID:    record.PostDraftID,
		VariationIndex: int(record.VariationIndex),
		Provider:       record.Provider,
		Prompt:         record.Prompt,
		FilePath:       record.FilePath,
		CostUSD:        record.CostUsd,
		Status:         record.Status,
	}
}
