package postgres

import (
	"context"
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"gorm.io/gorm"
)

type PostDraftRepository struct {
	db *gorm.DB
}

func NewPostDraftRepository(db *gorm.DB) *PostDraftRepository {
	return &PostDraftRepository{db: db}
}

func (r *PostDraftRepository) Create(ctx context.Context, draft *domain.PostDraft) error {
	if err := r.db.WithContext(ctx).Create(draft).Error; err != nil {
		return fmt.Errorf("create post draft: %w", err)
	}
	return nil
}

func (r *PostDraftRepository) ListByClientID(ctx context.Context, clientID int64) ([]domain.PostDraft, error) {
	var drafts []domain.PostDraft
	if err := r.db.WithContext(ctx).Where("client_id = ?", clientID).Order("created_at desc").Find(&drafts).Error; err != nil {
		return nil, fmt.Errorf("list post drafts by client id: %w", err)
	}
	return drafts, nil
}
