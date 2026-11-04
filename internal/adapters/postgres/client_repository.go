package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/model"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/query"
	"gorm.io/gen/field"
	"gorm.io/gorm"
)

type ClientRepository struct {
	q *query.Query
}

func NewClientRepository(db *gorm.DB) *ClientRepository {
	return &ClientRepository{q: query.Use(db)}
}

func (r *ClientRepository) Create(ctx context.Context, client *domain.Client) error {
	c := r.q.Client
	record := &model.Client{
		UserID:   client.UserID,
		Name:     client.Name,
		Material: client.Material,
		Goals:    client.Goals,
		Platform: client.Platform,
		Language: client.Language,
		Status:   client.Status,
	}

	if err := c.WithContext(ctx).Create(record); err != nil {
		return fmt.Errorf("create client: %w", err)
	}

	*client = *toDomainClient(record)
	return nil
}

func (r *ClientRepository) FindByID(ctx context.Context, id int64) (*domain.Client, error) {
	c := r.q.Client
	found, err := c.WithContext(ctx).Where(c.ID.Eq(id)).First()
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrClientNotFound
		}
		return nil, fmt.Errorf("find client by id: %w", err)
	}

	return toDomainClient(found), nil
}

func (r *ClientRepository) ListByUserID(ctx context.Context, userID int64) ([]domain.Client, error) {
	c := r.q.Client
	found, err := c.WithContext(ctx).Where(c.UserID.Eq(userID)).Order(c.CreatedAt.Desc()).Find()
	if err != nil {
		return nil, fmt.Errorf("list clients by user id: %w", err)
	}

	clients := make([]domain.Client, 0, len(found))
	for _, record := range found {
		clients = append(clients, *toDomainClient(record))
	}

	return clients, nil
}

func (r *ClientRepository) Update(ctx context.Context, client *domain.Client) error {
	c := r.q.Client
	result, err := c.WithContext(ctx).Where(c.ID.Eq(client.ID)).UpdateSimple(
		c.Name.Value(client.Name),
		c.Material.Value(client.Material),
		c.Goals.Value(client.Goals),
		c.Platform.Value(client.Platform),
		c.Language.Value(client.Language),
	)
	if err != nil {
		return fmt.Errorf("update client: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrClientNotFound
	}

	return nil
}

func (r *ClientRepository) Delete(ctx context.Context, id int64) error {
	c := r.q.Client
	if _, err := c.WithContext(ctx).Where(c.ID.Eq(id)).Delete(); err != nil {
		return fmt.Errorf("delete client: %w", err)
	}

	return nil
}

// UpdateInstagramCredentials persists the Instagram Graph API credentials
// (account ID, access token, and optional expiry) used to publish on
// behalf of the client.
func (r *ClientRepository) UpdateInstagramCredentials(ctx context.Context, id int64, accountID string, accessToken string, expiresAt *time.Time) error {
	c := r.q.Client
	assigns := []field.AssignExpr{
		c.InstagramAccountID.Value(accountID),
		c.InstagramAccessToken.Value(accessToken),
	}
	if expiresAt != nil {
		assigns = append(assigns, c.InstagramTokenExpiresAt.Value(*expiresAt))
	} else {
		assigns = append(assigns, c.InstagramTokenExpiresAt.Null())
	}

	result, err := c.WithContext(ctx).Where(c.ID.Eq(id)).UpdateSimple(assigns...)
	if err != nil {
		return fmt.Errorf("update client instagram credentials: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrClientNotFound
	}

	return nil
}

// UpdateTikTokCredentials persists the TikTok Content Posting API
// credentials (open_id, access token, and optional expiry) used to
// publish on behalf of the client, mirroring
// UpdateInstagramCredentials.
func (r *ClientRepository) UpdateTikTokCredentials(ctx context.Context, id int64, openID string, accessToken string, expiresAt *time.Time) error {
	c := r.q.Client
	assigns := []field.AssignExpr{
		c.TiktokOpenID.Value(openID),
		c.TiktokAccessToken.Value(accessToken),
		// Manually entered credentials have no refresh token; clear any
		// previous OAuth one so it can't overwrite the new credentials.
		c.TiktokRefreshToken.Null(),
		c.TiktokRefreshTokenExpiresAt.Null(),
	}
	if expiresAt != nil {
		assigns = append(assigns, c.TiktokTokenExpiresAt.Value(*expiresAt))
	} else {
		assigns = append(assigns, c.TiktokTokenExpiresAt.Null())
	}

	result, err := c.WithContext(ctx).Where(c.ID.Eq(id)).UpdateSimple(assigns...)
	if err != nil {
		return fmt.Errorf("update client tiktok credentials: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrClientNotFound
	}

	return nil
}

// UpdateTikTokOAuthTokens persists the result of a TikTok OAuth
// authorization-code exchange or token refresh: the account's open_id,
// the short-lived access token and its expiry, and the long-lived refresh
// token and its expiry.
func (r *ClientRepository) UpdateTikTokOAuthTokens(ctx context.Context, id int64, tokens domain.TikTokTokens) error {
	c := r.q.Client
	assigns := []field.AssignExpr{
		c.TiktokOpenID.Value(tokens.OpenID),
		c.TiktokAccessToken.Value(tokens.AccessToken),
		c.TiktokTokenExpiresAt.Value(tokens.AccessTokenExpiresAt),
		c.TiktokRefreshToken.Value(tokens.RefreshToken),
		c.TiktokRefreshTokenExpiresAt.Value(tokens.RefreshTokenExpiresAt),
		c.TiktokExpiryNotifiedAt.Null(),
	}

	result, err := c.WithContext(ctx).Where(c.ID.Eq(id)).UpdateSimple(assigns...)
	if err != nil {
		return fmt.Errorf("update client tiktok oauth tokens: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrClientNotFound
	}

	return nil
}

// UpdateLinkedInCredentials persists the LinkedIn member URN, access token
// and its expiry used to publish on behalf of the client.
func (r *ClientRepository) UpdateLinkedInCredentials(ctx context.Context, id int64, personURN string, accessToken string, expiresAt *time.Time) error {
	c := r.q.Client
	assigns := []field.AssignExpr{
		c.LinkedinPersonUrn.Value(personURN),
		c.LinkedinAccessToken.Value(accessToken),
	}
	if expiresAt != nil {
		assigns = append(assigns, c.LinkedinTokenExpiresAt.Value(*expiresAt))
	} else {
		assigns = append(assigns, c.LinkedinTokenExpiresAt.Null())
	}

	result, err := c.WithContext(ctx).Where(c.ID.Eq(id)).UpdateSimple(assigns...)
	if err != nil {
		return fmt.Errorf("update client linkedin credentials: %w", err)
	}
	if result.RowsAffected == 0 {
		return domain.ErrClientNotFound
	}

	return nil
}

// ListTikTokRefreshExpiring returns clients with an OAuth refresh token
// that expires at or before the given time and whose owner hasn't been
// notified yet.
func (r *ClientRepository) ListTikTokRefreshExpiring(ctx context.Context, before time.Time) ([]domain.Client, error) {
	c := r.q.Client
	rows, err := c.WithContext(ctx).
		Where(c.TiktokRefreshToken.IsNotNull(), c.TiktokRefreshTokenExpiresAt.Lte(before), c.TiktokExpiryNotifiedAt.IsNull()).
		Find()
	if err != nil {
		return nil, fmt.Errorf("list tiktok refresh expiring clients: %w", err)
	}
	out := make([]domain.Client, 0, len(rows))
	for _, m := range rows {
		out = append(out, *toDomainClient(m))
	}
	return out, nil
}

// MarkTikTokExpiryNotified records that the owner was warned about the
// client's TikTok refresh token expiry.
func (r *ClientRepository) MarkTikTokExpiryNotified(ctx context.Context, id int64, at time.Time) error {
	c := r.q.Client
	_, err := c.WithContext(ctx).Where(c.ID.Eq(id)).UpdateSimple(c.TiktokExpiryNotifiedAt.Value(at))
	if err != nil {
		return fmt.Errorf("mark tiktok expiry notified: %w", err)
	}
	return nil
}

func toDomainClient(m *model.Client) *domain.Client {
	return &domain.Client{
		ID:                          m.ID,
		UserID:                      m.UserID,
		Name:                        m.Name,
		Material:                    m.Material,
		Goals:                       m.Goals,
		Platform:                    m.Platform,
		Language:                    m.Language,
		Status:                      m.Status,
		InstagramAccountID:          m.InstagramAccountID,
		InstagramAccessToken:        m.InstagramAccessToken,
		InstagramTokenExpiresAt:     m.InstagramTokenExpiresAt,
		TikTokOpenID:                m.TiktokOpenID,
		TikTokAccessToken:           m.TiktokAccessToken,
		TikTokTokenExpiresAt:        m.TiktokTokenExpiresAt,
		TikTokRefreshToken:          m.TiktokRefreshToken,
		TikTokRefreshTokenExpiresAt: m.TiktokRefreshTokenExpiresAt,
		LinkedInPersonURN:           m.LinkedinPersonUrn,
		LinkedInAccessToken:         m.LinkedinAccessToken,
		LinkedInTokenExpiresAt:      m.LinkedinTokenExpiresAt,
		CreatedAt:                   m.CreatedAt,
		UpdatedAt:                   m.UpdatedAt,
	}
}
