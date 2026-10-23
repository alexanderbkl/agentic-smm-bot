package tiktokoauth

import (
	"context"
	"log"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

const (
	// expiryWarnWindow is how far ahead of the refresh token's expiry the
	// owner is warned.
	expiryWarnWindow = 7 * 24 * time.Hour
	// expiryCheckInterval is how often the watcher scans for expiries.
	expiryCheckInterval = 6 * time.Hour
)

// ExpiryStore is the persistence the ExpiryNotifier needs; satisfied by
// postgres.ClientRepository.
type ExpiryStore interface {
	ListTikTokRefreshExpiring(ctx context.Context, before time.Time) ([]domain.Client, error)
	MarkTikTokExpiryNotified(ctx context.Context, id int64, at time.Time) error
}

// ExpiryNotifier warns users on Telegram when a client's TikTok refresh
// token (~365 days) is about to expire or already has, so they can tap
// "Connect TikTok" again. Each connection is warned about once; a new
// OAuth connection resets that.
type ExpiryNotifier struct {
	Store ExpiryStore
	Users ports.UserRepository
	TG    ports.TelegramSender
	now   func() time.Time
}

// Run checks immediately and then periodically until ctx is cancelled.
func (n *ExpiryNotifier) Run(ctx context.Context) {
	ticker := time.NewTicker(expiryCheckInterval)
	defer ticker.Stop()
	for {
		if err := n.CheckOnce(ctx); err != nil {
			log.Printf("tiktok expiry check failed: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// CheckOnce sends notices for all newly expiring/expired refresh tokens.
func (n *ExpiryNotifier) CheckOnce(ctx context.Context) error {
	now := time.Now
	if n.now != nil {
		now = n.now
	}
	clients, err := n.Store.ListTikTokRefreshExpiring(ctx, now().Add(expiryWarnWindow))
	if err != nil {
		return err
	}
	for _, c := range clients {
		if c.TikTokRefreshTokenExpiresAt == nil {
			continue
		}
		user, err := n.Users.FindByID(ctx, c.UserID)
		if err != nil {
			log.Printf("tiktok expiry: load user %d: %v", c.UserID, err)
			continue
		}
		lang := i18n.Normalize(user.PreferredLanguage)
		expires := *c.TikTokRefreshTokenExpiresAt
		var text string
		if expires.After(now()) {
			text = i18n.T(lang, "client.tiktok_refresh_expiring", c.Name, expires.UTC().Format("2006-01-02"))
		} else {
			text = i18n.T(lang, "client.tiktok_refresh_expired", c.Name)
		}
		if err := n.TG.SendMessage(user.TelegramID, text); err != nil {
			log.Printf("tiktok expiry: notify user %d: %v", user.ID, err)
			continue
		}
		if err := n.Store.MarkTikTokExpiryNotified(ctx, c.ID, now()); err != nil {
			log.Printf("tiktok expiry: mark notified client %d: %v", c.ID, err)
		}
	}
	return nil
}
