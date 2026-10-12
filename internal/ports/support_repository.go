package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// SupportRepository stores users' support petitions.
type SupportRepository interface {
	Create(ctx context.Context, userID int64, message string) (*domain.SupportRequest, error)
	// List returns one page of requests with the given status (newest
	// last, so the oldest open request is handled first) plus the total.
	List(ctx context.Context, status string, limit, offset int) ([]domain.SupportRequest, int64, error)
	// Get returns the request or domain.ErrSupportRequestNotFound.
	Get(ctx context.Context, id int64) (*domain.SupportRequest, error)
	// SetStatus updates the status and, when reply is non-empty, stores it.
	SetStatus(ctx context.Context, id int64, status, reply string) error
}
