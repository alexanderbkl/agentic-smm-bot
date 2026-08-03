package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/model"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/query"
	"gorm.io/gorm"
)

type PostDraftRepository struct {
	q *query.Query
}

func NewPostDraftRepository(db *gorm.DB) *PostDraftRepository {
	return &PostDraftRepository{q: query.Use(db)}
}

func (r *PostDraftRepository) Create(ctx context.Context, draft *domain.PostDraft) error {
	p := r.q.PostDraft
	record := &model.PostDraft{
		ClientID:    draft.ClientID,
		UserID:      draft.UserID,
		Variation:   int32(draft.Variation),
		Caption:     draft.Caption,
		Hashtags:    draft.Hashtags,
		ImagePrompt: draft.ImagePrompt,
		Status:      draft.Status,
	}
	if err := p.WithContext(ctx).Create(record); err != nil {
		return fmt.Errorf("create post draft: %w", err)
	}
	*draft = *toDomainPostDraft(record)
	return nil
}

func (r *PostDraftRepository) ListByClientID(ctx context.Context, clientID int64) ([]domain.PostDraft, error) {
	p := r.q.PostDraft
	found, err := p.WithContext(ctx).Where(p.ClientID.Eq(clientID)).Order(p.CreatedAt.Desc()).Find()
	if err != nil {
		return nil, fmt.Errorf("list post drafts by client id: %w", err)
	}

	drafts := make([]domain.PostDraft, 0, len(found))
	for _, draft := range found {
		drafts = append(drafts, *toDomainPostDraft(draft))
	}

	return drafts, nil
}

func (r *PostDraftRepository) FindByID(ctx context.Context, id int64) (*domain.PostDraft, error) {
	p := r.q.PostDraft
	found, err := p.WithContext(ctx).Where(p.ID.Eq(id)).First()
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrPostDraftNotFound
		}
		return nil, fmt.Errorf("find post draft by id: %w", err)
	}
	return toDomainPostDraft(found), nil
}

func (r *PostDraftRepository) Delete(ctx context.Context, id int64) error {
	p := r.q.PostDraft
	result, err := p.WithContext(ctx).Where(p.ID.Eq(id)).Delete()
	if err != nil {
		return fmt.Errorf("delete post draft: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrPostDraftNotFound
	}
	return nil
}

// UpdateStatus sets the post draft's status column, e.g. transitioning it
// to domain.PostDraftStatusPublished after a successful publish.
func (r *PostDraftRepository) UpdateStatus(ctx context.Context, id int64, status string) error {
	p := r.q.PostDraft
	result, err := p.WithContext(ctx).Where(p.ID.Eq(id)).UpdateSimple(p.Status.Value(status))
	if err != nil {
		return fmt.Errorf("update post draft status: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrPostDraftNotFound
	}
	return nil
}

func toDomainPostDraft(m *model.PostDraft) *domain.PostDraft {
	return &domain.PostDraft{
		ID:          m.ID,
		ClientID:    m.ClientID,
		UserID:      m.UserID,
		Variation:   int(m.Variation),
		Caption:     m.Caption,
		Hashtags:    m.Hashtags,
		ImagePrompt: m.ImagePrompt,
		Status:      m.Status,
		CreatedAt:   m.CreatedAt,
		UpdatedAt:   m.UpdatedAt,
	}
}
