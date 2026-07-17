package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

type UserMessageRepository interface {
	Create(ctx context.Context, message domain.UserMessage) error
}
