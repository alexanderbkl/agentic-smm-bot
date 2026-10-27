package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
)

// ErrTikTokOAuthUnavailable is returned when the web UI asks for a TikTok
// authorization link but TikTok OAuth isn't configured on the server.
var ErrTikTokOAuthUnavailable = errors.New("tiktok oauth is not configured")

// TikTokWebAuthLinker builds TikTok OAuth links for authorizations started
// from the web UI; implemented by tiktokoauth.Service.
type TikTokWebAuthLinker interface {
	Enabled() bool
	WebLinkFor(clientID, chatID int64, lang string) string
}

// Integrations describes the social-connection settings the web UI needs
// to render its "Connect Instagram/TikTok" and "Buy credits" flows.
type Integrations struct {
	ContactEmail       string
	ContactTelegram    string
	TikTokOAuthEnabled bool
	BotUsername        string
}

// SetIntegrations configures the TikTok OAuth linker (may be nil) and the
// developer contact details shown in the connection guides.
func (w *WebUseCase) SetIntegrations(tiktok TikTokWebAuthLinker, contactEmail, contactTelegram string) {
	w.tiktokLinker = tiktok
	w.contactEmail = strings.TrimSpace(contactEmail)
	w.contactTelegram = strings.TrimPrefix(strings.TrimSpace(contactTelegram), "@")
}

func (w *WebUseCase) tiktokOAuthEnabled() bool {
	return w.tiktokLinker != nil && w.tiktokLinker.Enabled()
}

// GetIntegrations returns the public integration settings for the web UI.
func (w *WebUseCase) GetIntegrations() Integrations {
	return Integrations{
		ContactEmail:       w.contactEmail,
		ContactTelegram:    w.contactTelegram,
		TikTokOAuthEnabled: w.tiktokOAuthEnabled(),
		BotUsername:        w.botUsername,
	}
}

// ConnectInstagram stores the Instagram Graph API account ID and
// long-lived access token for a client the user owns, mirroring the bot's
// "Connect Instagram" wizard.
func (w *WebUseCase) ConnectInstagram(ctx context.Context, userID, clientID int64, accountID, accessToken string) (*domain.Client, error) {
	accountID = strings.TrimSpace(accountID)
	accessToken = strings.TrimSpace(accessToken)
	if accountID == "" || accessToken == "" {
		return nil, fmt.Errorf("%w: account_id and access_token are required", ErrInvalidInput)
	}
	for _, r := range accountID {
		if r < '0' || r > '9' {
			return nil, fmt.Errorf("%w: account_id must be the numeric Instagram account ID", ErrInvalidInput)
		}
	}
	if _, err := w.loadOwnedClient(ctx, userID, clientID); err != nil {
		return nil, err
	}
	if err := w.clients.UpdateInstagramCredentials(ctx, clientID, accountID, accessToken, nil); err != nil {
		return nil, fmt.Errorf("update client instagram credentials: %w", err)
	}
	return w.clients.FindByID(ctx, clientID)
}

// TikTokAuthorizationURL returns the TikTok consent URL for connecting a
// client the user owns. The callback stores the tokens, notifies the
// user's Telegram chat and redirects the browser back to the web UI.
func (w *WebUseCase) TikTokAuthorizationURL(ctx context.Context, userID, clientID int64) (string, error) {
	if !w.tiktokOAuthEnabled() {
		return "", ErrTikTokOAuthUnavailable
	}
	client, err := w.loadOwnedClient(ctx, userID, clientID)
	if err != nil {
		return "", err
	}
	user, err := w.users.FindByID(ctx, userID)
	if err != nil {
		return "", err
	}
	// A private chat with the bot shares the user's Telegram ID.
	return w.tiktokLinker.WebLinkFor(client.ID, user.TelegramID, string(i18n.Normalize(user.PreferredLanguage))), nil
}
