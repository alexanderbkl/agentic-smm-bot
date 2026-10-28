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

// APITokenRepository is the gorm-backed ports.APITokenRepository
// implementation, persisting hashed personal API tokens in api_tokens.
type APITokenRepository struct {
	q *query.Query
}

func NewAPITokenRepository(db *gorm.DB) *APITokenRepository {
	return &APITokenRepository{q: query.Use(db)}
}

func (r *APITokenRepository) Create(ctx context.Context, token *domain.APIToken) error {
	t := r.q.APIToken
	record := &model.APIToken{
		UserID:    token.UserID,
		Name:      token.Name,
		TokenHash: token.TokenHash,
		Prefix:    token.Prefix,
		ExpiresAt: token.ExpiresAt,
	}
	if err := t.WithContext(ctx).Create(record); err != nil {
		return fmt.Errorf("create api token: %w", err)
	}
	*token = *toDomainAPIToken(record)
	return nil
}

func (r *APITokenRepository) ListByUserID(ctx context.Context, userID int64) ([]domain.APIToken, error) {
	t := r.q.APIToken
	rows, err := t.WithContext(ctx).Where(t.UserID.Eq(userID)).Order(t.CreatedAt.Desc(), t.ID.Desc()).Find()
	if err != nil {
		return nil, fmt.Errorf("list api tokens: %w", err)
	}
	out := make([]domain.APIToken, 0, len(rows))
	for _, row := range rows {
		out = append(out, *toDomainAPIToken(row))
	}
	return out, nil
}

func (r *APITokenRepository) Delete(ctx context.Context, userID, id int64) error {
	t := r.q.APIToken
	result, err := t.WithContext(ctx).Where(t.ID.Eq(id), t.UserID.Eq(userID)).Delete()
	if err != nil {
		return fmt.Errorf("delete api token: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrAPITokenNotFound
	}
	return nil
}

func (r *APITokenRepository) GetByHash(ctx context.Context, tokenHash string) (*domain.APIToken, error) {
	t := r.q.APIToken
	found, err := t.WithContext(ctx).Where(t.TokenHash.Eq(tokenHash)).First()
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrAPITokenNotFound
		}
		return nil, fmt.Errorf("find api token: %w", err)
	}
	return toDomainAPIToken(found), nil
}

func (r *APITokenRepository) UpdateLastUsed(ctx context.Context, id int64, usedAt time.Time) error {
	t := r.q.APIToken
	if _, err := t.WithContext(ctx).Where(t.ID.Eq(id)).UpdateSimple(t.LastUsedAt.Value(usedAt), t.UpdatedAt.Value(usedAt)); err != nil {
		return fmt.Errorf("update api token last used: %w", err)
	}
	return nil
}

func toDomainAPIToken(m *model.APIToken) *domain.APIToken {
	return &domain.APIToken{
		ID:         m.ID,
		UserID:     m.UserID,
		Name:       m.Name,
		TokenHash:  m.TokenHash,
		Prefix:     m.Prefix,
		ExpiresAt:  m.ExpiresAt,
		LastUsedAt: m.LastUsedAt,
		CreatedAt:  m.CreatedAt,
		UpdatedAt:  m.UpdatedAt,
	}
}
