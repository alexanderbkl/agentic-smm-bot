package tiktokoauth

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

type expStore struct {
	clients []domain.Client
	marked  []int64
}

func (s *expStore) ListTikTokRefreshExpiring(ctx context.Context, before time.Time) ([]domain.Client, error) {
	return s.clients, nil
}
func (s *expStore) MarkTikTokExpiryNotified(ctx context.Context, id int64, at time.Time) error {
	s.marked = append(s.marked, id)
	return nil
}

type expUsers struct{ ports.UserRepository }

func (expUsers) FindByID(ctx context.Context, id int64) (*domain.User, error) {
	return &domain.User{ID: id, TelegramID: 99, PreferredLanguage: "en"}, nil
}

type expTG struct {
	ports.TelegramSender
	sent []string
}

func (t *expTG) SendMessage(chatID int64, text string) error {
	t.sent = append(t.sent, text)
	return nil
}

func TestExpiryNotifier(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	soon, past := now.Add(24*time.Hour), now.Add(-time.Hour)
	store := &expStore{clients: []domain.Client{
		{ID: 1, Name: "Soon", TikTokRefreshTokenExpiresAt: &soon},
		{ID: 2, Name: "Past", TikTokRefreshTokenExpiresAt: &past},
	}}
	tg := &expTG{}
	n := &ExpiryNotifier{Store: store, Users: expUsers{}, TG: tg, now: func() time.Time { return now }}
	if err := n.CheckOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(tg.sent) != 2 || len(store.marked) != 2 {
		t.Fatalf("sent=%d marked=%d", len(tg.sent), len(store.marked))
	}
	if !strings.Contains(tg.sent[0], "2026-01-02") || !strings.Contains(tg.sent[1], "Past") {
		t.Fatalf("unexpected messages %v", tg.sent)
	}
}
