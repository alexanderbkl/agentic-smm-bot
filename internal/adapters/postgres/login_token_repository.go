package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/model"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/query"
	"gorm.io/gorm"
)

// LoginTokenRepository is the gorm-backed ports.LoginTokenRepository
// implementation, persisting one-time Web UI login tokens in the
// web_login_tokens table.
type LoginTokenRepository struct {
	q *query.Query
}

func NewLoginTokenRepository(db *gorm.DB) *LoginTokenRepository {
	return &LoginTokenRepository{q: query.Use(db)}
}

func (r *LoginTokenRepository) Create(ctx context.Context, token *domain.LoginToken) error {
	t := r.q.WebLoginToken
	record := &model.WebLoginToken{
		Token:     token.Token,
		UserID:    token.UserID,
		ExpiresAt: token.ExpiresAt,
	}

	if err := t.WithContext(ctx).Create(record); err != nil {
		return fmt.Errorf("create login token: %w", err)
	}

	*token = *toDomainLoginToken(record)
	return nil
}

func (r *LoginTokenRepository) FindByToken(ctx context.Context, token string) (*domain.LoginToken, error) {
	t := r.q.WebLoginToken
	found, err := t.WithContext(ctx).Where(t.Token.Eq(token)).First()
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrLoginTokenNotFound
		}
		return nil, fmt.Errorf("find login token: %w", err)
	}

	return toDomainLoginToken(found), nil
}

func (r *LoginTokenRepository) MarkUsed(ctx context.Context, id int64) error {
	t := r.q.WebLoginToken
	result, err := t.WithContext(ctx).Where(t.ID.Eq(id)).UpdateSimple(t.UsedAt.Value(time.Now()))
	if err != nil {
		return fmt.Errorf("mark login token used: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrLoginTokenNotFound
	}

	return nil
}

func toDomainLoginToken(m *model.WebLoginToken) *domain.LoginToken {
	return &domain.LoginToken{
		ID:        m.ID,
		Token:     m.Token,
		UserID:    m.UserID,
		ExpiresAt: m.ExpiresAt,
		UsedAt:    m.UsedAt,
		CreatedAt: m.CreatedAt,
	}
}
