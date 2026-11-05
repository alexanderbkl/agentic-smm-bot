package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/model"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/query"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type PostDraftRepository struct {
	q  *query.Query
	db *gorm.DB
}

func NewPostDraftRepository(db *gorm.DB) *PostDraftRepository {
	return &PostDraftRepository{q: query.Use(db), db: db}
}

func (r *PostDraftRepository) Create(ctx context.Context, draft *domain.PostDraft) error {
	p := r.q.PostDraft
	record := &model.PostDraft{
		ClientID:         draft.ClientID,
		UserID:           draft.UserID,
		Variation:        int32(draft.Variation),
		Caption:          draft.Caption,
		Hashtags:         draft.Hashtags,
		CaptionInstagram: draft.CaptionInstagram,
		CaptionTiktok:    draft.CaptionTikTok,
		CaptionLinkedin:  draft.CaptionLinkedIn,
		ImagePrompt:      draft.ImagePrompt,
		Status:           draft.Status,
		LlmProvider:      draft.LLMProvider,
		CostUsd:          draft.CostUSD,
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

func (r *PostDraftRepository) UpdateContent(ctx context.Context, id int64, caption, captionInstagram, captionTikTok, captionLinkedIn, hashtags string) error {
	p := r.q.PostDraft
	result, err := p.WithContext(ctx).Where(p.ID.Eq(id)).UpdateSimple(
		p.Caption.Value(caption),
		p.CaptionInstagram.Value(captionInstagram),
		p.CaptionTiktok.Value(captionTikTok),
		p.CaptionLinkedin.Value(captionLinkedIn),
		p.Hashtags.Value(hashtags),
	)
	if err != nil {
		return fmt.Errorf("update post draft content: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrPostDraftNotFound
	}
	return nil
}

func toDomainPostDraft(m *model.PostDraft) *domain.PostDraft {
	return &domain.PostDraft{
		ID:               m.ID,
		ClientID:         m.ClientID,
		UserID:           m.UserID,
		Variation:        int(m.Variation),
		Caption:          m.Caption,
		CaptionInstagram: m.CaptionInstagram,
		CaptionTikTok:    m.CaptionTiktok,
		CaptionLinkedIn:  m.CaptionLinkedin,
		Hashtags:         m.Hashtags,
		ImagePrompt:      m.ImagePrompt,
		Status:           m.Status,
		CreatedAt:        m.CreatedAt,
		UpdatedAt:        m.UpdatedAt,
		ScheduledAt:      m.ScheduledAt,
		ScheduledChatID:  m.ScheduledChatID,
		RiverJobID:       m.RiverJobID,
		LLMProvider:      m.LlmProvider,
		CostUSD:          m.CostUsd,
	}
}

// Schedule marks the draft as domain.PostDraftStatusScheduled and enqueues a
// background job to publish it, using the "transactional outbox" pattern:
// both the draft update and the job enqueue happen inside the same database
// transaction, so they are guaranteed to commit or roll back together. It
// opens a raw *sql.Tx (rather than gorm's own Begin) because River's
// InsertTx needs a *sql.Tx handle, and wraps that same *sql.Tx back into a
// short-lived *gorm.DB so the post_drafts update goes through gorm-gen's
// generated query API inside that transaction.
func (r *PostDraftRepository) Schedule(ctx context.Context, id int64, scheduledAt time.Time, chatID int64, enqueue func(ctx context.Context, tx *sql.Tx) (jobID int64, err error)) error {
	sqlDB, err := r.db.DB()
	if err != nil {
		return fmt.Errorf("get sql db from gorm: %w", err)
	}

	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // rollback after commit is a no-op

	jobID, err := enqueue(ctx, tx)
	if err != nil {
		return fmt.Errorf("enqueue publish job: %w", err)
	}

	gtx, err := gorm.Open(postgres.New(postgres.Config{Conn: tx}), &gorm.Config{})
	if err != nil {
		return fmt.Errorf("wrap transaction with gorm: %w", err)
	}

	p := query.Use(gtx).PostDraft
	result, err := p.WithContext(ctx).Where(p.ID.Eq(id)).UpdateSimple(
		p.Status.Value(domain.PostDraftStatusScheduled),
		p.ScheduledAt.Value(scheduledAt),
		p.ScheduledChatID.Value(chatID),
		p.RiverJobID.Value(jobID),
	)
	if err != nil {
		return fmt.Errorf("update post draft scheduling fields: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrPostDraftNotFound
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}
