package ports

import (
	"context"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// ClientRepository defines persistence operations for clients owned by a
// Telegram user.
type ClientRepository interface {
	Create(ctx context.Context, client *domain.Client) error
	FindByID(ctx context.Context, id int64) (*domain.Client, error)
	ListByUserID(ctx context.Context, userID int64) ([]domain.Client, error)
	Update(ctx context.Context, client *domain.Client) error
	Delete(ctx context.Context, id int64) error
	// UpdateInstagramCredentials persists the Instagram Graph API
	// credentials used by ports.SocialPublisher to publish on behalf of
	// this client.
	UpdateInstagramCredentials(ctx context.Context, id int64, accountID string, accessToken string, expiresAt *time.Time) error
	// UpdateTikTokCredentials persists the TikTok Content Posting API
	// credentials used by ports.SocialPublisher to publish on behalf of
	// this client, mirroring UpdateInstagramCredentials.
	UpdateTikTokCredentials(ctx context.Context, id int64, openID string, accessToken string, expiresAt *time.Time) error
	// UpdateLinkedInCredentials persists the LinkedIn person URN and OAuth
	// access token used by ports.SocialPublisher to publish on behalf of
	// this client.
	UpdateLinkedInCredentials(ctx context.Context, id int64, personURN string, accessToken string, expiresAt *time.Time) error
}
