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

type UserRepository struct {
	q  *query.Query
	db *gorm.DB
}

func NewUserRepository(db *gorm.DB) *UserRepository {
	return &UserRepository{q: query.Use(db), db: db}
}

func (r *UserRepository) FindByTelegramID(ctx context.Context, telegramID int64) (*domain.User, error) {
	u := r.q.User
	found, err := u.WithContext(ctx).Where(u.TelegramID.Eq(telegramID)).First()
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrUserNotFound
		}
		return nil, fmt.Errorf("find user by telegram id: %w", err)
	}

	return toDomainUser(found), nil
}

func (r *UserRepository) FindByID(ctx context.Context, id int64) (*domain.User, error) {
	u := r.q.User
	found, err := u.WithContext(ctx).Where(u.ID.Eq(id)).First()
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrUserNotFound
		}
		return nil, fmt.Errorf("find user by id: %w", err)
	}

	return toDomainUser(found), nil
}

func (r *UserRepository) Create(ctx context.Context, user *domain.User) error {
	u := r.q.User
	record := &model.User{
		TelegramID:   user.TelegramID,
		Username:     user.Username,
		FirstName:    user.FirstName,
		LanguageCode: user.LanguageCode,
		Status:       user.Status,
	}

	if err := u.WithContext(ctx).Create(record); err != nil {
		return fmt.Errorf("create user: %w", err)
	}

	*user = *toDomainUser(record)
	return nil
}

func (r *UserRepository) UpdateLastSeen(ctx context.Context, id int64) error {
	u := r.q.User
	_, err := u.WithContext(ctx).Where(u.ID.Eq(id)).UpdateSimple(u.LastSeenAt.Value(time.Now()))
	if err != nil {
		return fmt.Errorf("update user last seen: %w", err)
	}

	return nil
}

// SetAcquisitionSource persists the sanitized /start payload for a user.
// Raw SQL because acquisition_source is intentionally not part of the
// generated gorm model yet: the app never reads it, only analytics SQL does.
func (r *UserRepository) SetAcquisitionSource(ctx context.Context, id int64, source string) error {
	if source == "" {
		return nil
	}
	if err := r.db.WithContext(ctx).
		Exec("UPDATE users SET acquisition_source = ? WHERE id = ?", source, id).Error; err != nil {
		return fmt.Errorf("set user acquisition source: %w", err)
	}
	return nil
}

// UpdateLanguage persists the user's chosen preferred language.
func (r *UserRepository) UpdateLanguage(ctx context.Context, id int64, language string) error {
	u := r.q.User
	_, err := u.WithContext(ctx).Where(u.ID.Eq(id)).UpdateSimple(u.LanguageCode.Value(language))
	if err != nil {
		return fmt.Errorf("update user language: %w", err)
	}

	return nil
}

func toDomainUser(m *model.User) *domain.User {
	return &domain.User{
		ID:                m.ID,
		TelegramID:        m.TelegramID,
		Username:          m.Username,
		FirstName:         m.FirstName,
		LanguageCode:      m.LanguageCode,
		PreferredLanguage: m.LanguageCode,
		Status:            m.Status,
		CreatedAt:         m.CreatedAt,
		UpdatedAt:         m.UpdatedAt,
		LastSeenAt:        m.LastSeenAt,
	}
}
