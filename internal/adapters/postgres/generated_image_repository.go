package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"gorm.io/gorm"
)

// GeneratedImageRepository persists domain.GeneratedImage rows directly via
// gorm's naming convention (struct fields map to snake_case columns),
// mirroring PostDraftRepository rather than the gorm/gen generated query
// package.
type GeneratedImageRepository struct {
	db *gorm.DB
}

func NewGeneratedImageRepository(db *gorm.DB) *GeneratedImageRepository {
	return &GeneratedImageRepository{db: db}
}

func (r *GeneratedImageRepository) Create(ctx context.Context, image *domain.GeneratedImage) error {
	if err := r.db.WithContext(ctx).Create(image).Error; err != nil {
		return fmt.Errorf("create generated image: %w", err)
	}
	return nil
}

func (r *GeneratedImageRepository) FindByID(ctx context.Context, id int64) (*domain.GeneratedImage, error) {
	var image domain.GeneratedImage
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&image).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrGeneratedImageNotFound
		}
		return nil, fmt.Errorf("find generated image by id: %w", err)
	}
	return &image, nil
}

func (r *GeneratedImageRepository) ListByClientID(ctx context.Context, clientID int64) ([]domain.GeneratedImage, error) {
	var images []domain.GeneratedImage
	if err := r.db.WithContext(ctx).Where("client_id = ?", clientID).Order("created_at desc").Find(&images).Error; err != nil {
		return nil, fmt.Errorf("list generated images by client id: %w", err)
	}
	return images, nil
}

func (r *GeneratedImageRepository) AttachToPostDraft(ctx context.Context, id int64, postDraftID int64) error {
	result := r.db.WithContext(ctx).Model(&domain.GeneratedImage{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"post_draft_id": postDraftID,
			"status":        domain.ImageStatusSaved,
		})
	if result.Error != nil {
		return fmt.Errorf("attach generated image to post draft: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domain.ErrGeneratedImageNotFound
	}
	return nil
}

func (r *GeneratedImageRepository) Delete(ctx context.Context, id int64) error {
	result := r.db.WithContext(ctx).Where("id = ?", id).Delete(&domain.GeneratedImage{})
	if result.Error != nil {
		return fmt.Errorf("delete generated image: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domain.ErrGeneratedImageNotFound
	}
	return nil
}
