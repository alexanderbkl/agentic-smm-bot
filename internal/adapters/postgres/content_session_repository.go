package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/model"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/query"
	"gorm.io/gorm"
)

// ContentSessionRepository persists domain.ContentSession rows, storing the
// variations as a JSONB array.
type ContentSessionRepository struct {
	q *query.Query
}

func NewContentSessionRepository(db *gorm.DB) *ContentSessionRepository {
	return &ContentSessionRepository{q: query.Use(db)}
}

func (r *ContentSessionRepository) Create(ctx context.Context, session *domain.ContentSession) error {
	variations, err := marshalVariations(session.Variations)
	if err != nil {
		return err
	}
	metadata, err := marshalMetadata(session.Metadata)
	if err != nil {
		return err
	}
	record := &model.ContentEngineSession{
		ClientID:     session.ClientID,
		UserID:       session.UserID,
		Kind:         session.Kind,
		Topic:        session.Topic,
		Instructions: session.Instructions,
		Language:     session.Language,
		SystemPrompt: session.SystemPrompt,
		Variations:   variations,
		Metadata:     metadata,
		Status:       session.Status,
	}
	if err := r.q.ContentEngineSession.WithContext(ctx).Create(record); err != nil {
		return fmt.Errorf("create content session: %w", err)
	}
	session.ID = record.ID
	session.CreatedAt = record.CreatedAt
	session.UpdatedAt = record.UpdatedAt
	return nil
}

func (r *ContentSessionRepository) FindByID(ctx context.Context, id int64) (*domain.ContentSession, error) {
	s := r.q.ContentEngineSession
	found, err := s.WithContext(ctx).Where(s.ID.Eq(id)).First()
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrContentSessionNotFound
		}
		return nil, fmt.Errorf("find content session by id: %w", err)
	}
	return toDomainContentSession(found)
}

func (r *ContentSessionRepository) ListByClientID(ctx context.Context, clientID int64, kind string, limit, offset int) ([]domain.ContentSession, int64, error) {
	s := r.q.ContentEngineSession
	do := s.WithContext(ctx).Where(s.ClientID.Eq(clientID))
	if kind != "" {
		do = do.Where(s.Kind.Eq(kind))
	}
	total, err := do.Count()
	if err != nil {
		return nil, 0, fmt.Errorf("count content sessions: %w", err)
	}
	found, err := do.Order(s.CreatedAt.Desc(), s.ID.Desc()).Limit(limit).Offset(offset).Find()
	if err != nil {
		return nil, 0, fmt.Errorf("list content sessions by client id: %w", err)
	}
	out := make([]domain.ContentSession, 0, len(found))
	for _, record := range found {
		session, err := toDomainContentSession(record)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *session)
	}
	return out, total, nil
}

func (r *ContentSessionRepository) UpdateVariations(ctx context.Context, id int64, instructions string, variations []domain.ContentSessionVariation) error {
	encoded, err := marshalVariations(variations)
	if err != nil {
		return err
	}
	s := r.q.ContentEngineSession
	result, err := s.WithContext(ctx).Where(s.ID.Eq(id)).UpdateSimple(
		s.Instructions.Value(instructions),
		s.Variations.Value(encoded),
		s.UpdatedAt.Value(time.Now()),
	)
	if err != nil {
		return fmt.Errorf("update content session variations: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrContentSessionNotFound
	}
	return nil
}

func (r *ContentSessionRepository) UpdateMetadata(ctx context.Context, id int64, metadata map[string]any) error {
	encoded, err := marshalMetadata(metadata)
	if err != nil {
		return err
	}
	s := r.q.ContentEngineSession
	result, err := s.WithContext(ctx).Where(s.ID.Eq(id)).UpdateSimple(
		s.Metadata.Value(encoded),
		s.UpdatedAt.Value(time.Now()),
	)
	if err != nil {
		return fmt.Errorf("update content session metadata: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrContentSessionNotFound
	}
	return nil
}

func (r *ContentSessionRepository) UpdateStatus(ctx context.Context, id int64, status string) error {
	s := r.q.ContentEngineSession
	result, err := s.WithContext(ctx).Where(s.ID.Eq(id)).UpdateSimple(
		s.Status.Value(status),
		s.UpdatedAt.Value(time.Now()),
	)
	if err != nil {
		return fmt.Errorf("update content session status: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrContentSessionNotFound
	}
	return nil
}

func marshalVariations(variations []domain.ContentSessionVariation) (string, error) {
	if variations == nil {
		variations = []domain.ContentSessionVariation{}
	}
	b, err := json.Marshal(variations)
	if err != nil {
		return "", fmt.Errorf("marshal content session variations: %w", err)
	}
	return string(b), nil
}

// marshalMetadata renders the session's metadata object as JSON, defaulting
// to an empty object so the NOT NULL column never stores NULL.
func marshalMetadata(metadata map[string]any) (string, error) {
	if metadata == nil {
		metadata = map[string]any{}
	}
	b, err := json.Marshal(metadata)
	if err != nil {
		return "", fmt.Errorf("marshal content session metadata: %w", err)
	}
	return string(b), nil
}

func toDomainContentSession(record *model.ContentEngineSession) (*domain.ContentSession, error) {
	var variations []domain.ContentSessionVariation
	if record.Variations != "" {
		if err := json.Unmarshal([]byte(record.Variations), &variations); err != nil {
			return nil, fmt.Errorf("unmarshal content session variations: %w", err)
		}
	}
	metadata := map[string]any{}
	if record.Metadata != "" {
		if err := json.Unmarshal([]byte(record.Metadata), &metadata); err != nil {
			return nil, fmt.Errorf("unmarshal content session metadata: %w", err)
		}
	}
	return &domain.ContentSession{
		ID:           record.ID,
		ClientID:     record.ClientID,
		UserID:       record.UserID,
		Kind:         record.Kind,
		Topic:        record.Topic,
		Instructions: record.Instructions,
		Language:     record.Language,
		SystemPrompt: record.SystemPrompt,
		Variations:   variations,
		Metadata:     metadata,
		Status:       record.Status,
		CreatedAt:    record.CreatedAt,
		UpdatedAt:    record.UpdatedAt,
	}, nil
}
