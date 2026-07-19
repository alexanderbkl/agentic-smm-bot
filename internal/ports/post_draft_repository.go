package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

type PostDraftRepository interface {
	Create(ctx context.Context, draft *domain.PostDraft) error
	ListByClientID(ctx context.Context, clientID int64) ([]domain.PostDraft, error)
}
