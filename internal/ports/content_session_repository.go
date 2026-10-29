package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// ContentSessionRepository persists Content Engine generations so the web
// UI can resume them after a reload.
type ContentSessionRepository interface {
	Create(ctx context.Context, session *domain.ContentSession) error
	FindByID(ctx context.Context, id int64) (*domain.ContentSession, error)
	// ListByClientID returns the client's sessions newest first plus the
	// total count, honoring limit/offset. kind, when non-empty, restricts
	// the result to that Content Engine flow.
	ListByClientID(ctx context.Context, clientID int64, kind string, limit, offset int) ([]domain.ContentSession, int64, error)
	// UpdateVariations replaces the variations and instructions of a session.
	UpdateVariations(ctx context.Context, id int64, instructions string, variations []domain.ContentSessionVariation) error
	// UpdateMetadata replaces the session's metadata JSONB object.
	UpdateMetadata(ctx context.Context, id int64, metadata map[string]any) error
	UpdateStatus(ctx context.Context, id int64, status string) error
}
