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

// ErrTikTokConnectPaused is returned when the web UI asks for a TikTok
// authorization link while the app is under review by TikTok.
var ErrTikTokConnectPaused = errors.New("tiktok connections are paused while the app is under review")

// TikTokWebAuthLinker builds TikTok OAuth links for authorizations started
// from the web UI; implemented by tiktokoauth.Service.
type TikTokWebAuthLinker interface {
	Enabled() bool
	WebLinkFor(clientID, chatID int64, lang string) string
}

// ErrLinkedInOAuthUnavailable is returned when the web UI asks for a
// LinkedIn authorization link but LinkedIn OAuth isn't configured.
var ErrLinkedInOAuthUnavailable = errors.New("linkedin oauth is not configured")

// LinkedInWebAuthLinker builds LinkedIn OAuth links for authorizations
// started from the web UI; implemented by linkedinoauth.Service.
type LinkedInWebAuthLinker interface {
	Enabled() bool
	WebLinkFor(clientID, chatID int64, lang string) string
}

// Integrations describes the social-connection settings the web UI needs
// to render its "Connect Instagram/TikTok" and "Buy credits" flows.
type Integrations struct {
	ContactEmail       string
	ContactTelegram    string
	TikTokOAuthEnabled bool
	// TikTokConnectPaused is true while TikTok reviews the app: new
	// authorizations cannot succeed, so the UI shows the review notice
	// instead of a Connect button.
	TikTokConnectPaused bool
	// LinkedInOAuthEnabled is true when the server has LinkedIn OAuth set up.
	LinkedInOAuthEnabled bool
	BotUsername          string
}

// SetIntegrations configures the TikTok OAuth linker (may be nil) and the
// developer contact details shown in the connection guides.
func (w *WebUseCase) SetIntegrations(tiktok TikTokWebAuthLinker, contactEmail, contactTelegram string) {
	w.tiktokLinker = tiktok
	w.contactEmail = strings.TrimSpace(contactEmail)
	w.contactTelegram = strings.TrimPrefix(strings.TrimSpace(contactTelegram), "@")
}

// SetLinkedInOAuth enables the web UI's "Connect LinkedIn" flow (may be nil).
func (w *WebUseCase) SetLinkedInOAuth(l LinkedInWebAuthLinker) {
	w.linkedinLinker = l
}

func (w *WebUseCase) linkedinOAuthEnabled() bool {
	return w.linkedinLinker != nil && w.linkedinLinker.Enabled()
}

// LinkedInAuthorizationURL returns the LinkedIn consent URL for connecting
// a client the user owns. The callback stores the token, notifies the
// user's Telegram chat and redirects the browser back to the web UI.
func (w *WebUseCase) LinkedInAuthorizationURL(ctx context.Context, userID, clientID int64) (string, error) {
	if !w.linkedinOAuthEnabled() {
		return "", ErrLinkedInOAuthUnavailable
	}
	client, err := w.loadOwnedClient(ctx, userID, clientID)
	if err != nil {
		return "", err
	}
	user, err := w.users.FindByID(ctx, userID)
	if err != nil {
		return "", err
	}
	return w.linkedinLinker.WebLinkFor(client.ID, user.TelegramID, string(i18n.Normalize(user.PreferredLanguage))), nil
}

func (w *WebUseCase) tiktokOAuthEnabled() bool {
	return w.tiktokLinker != nil && w.tiktokLinker.Enabled()
}

// GetIntegrations returns the public integration settings for the web UI.
func (w *WebUseCase) GetIntegrations() Integrations {
	return Integrations{
		ContactEmail:         w.contactEmail,
		ContactTelegram:      w.contactTelegram,
		TikTokOAuthEnabled:   w.tiktokOAuthEnabled(),
		TikTokConnectPaused:  tiktokConnectPaused,
		LinkedInOAuthEnabled: w.linkedinOAuthEnabled(),
		BotUsername:          w.botUsername,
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
	if tiktokConnectPaused {
		return "", ErrTikTokConnectPaused
	}
	user, err := w.users.FindByID(ctx, userID)
	if err != nil {
		return "", err
	}
	// A private chat with the bot shares the user's Telegram ID.
	return w.tiktokLinker.WebLinkFor(client.ID, user.TelegramID, string(i18n.Normalize(user.PreferredLanguage))), nil
}
