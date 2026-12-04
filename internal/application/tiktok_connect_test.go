package application

import (
	"context"
	"strings"
	"testing"
)

// fakeTikTokAuthLinker stands in for tiktokoauth.Service so the paused path
// can be tested with OAuth fully configured.
type fakeTikTokAuthLinker struct{}

func (fakeTikTokAuthLinker) Enabled() bool { return true }
func (fakeTikTokAuthLinker) LinkFor(clientID, chatID int64, lang string) string {
	return "https://tiktok.example/authorize"
}

// With the app live, "Connect TikTok" must hand out the authorization link
// instead of the old "under review" notice.
func TestConnectTikTokOffersAuthorization(t *testing.T) {
	uc, tg, clients, _, _, _, _ := newActivationBot(t, &fakeIdeasLLM{})
	uc.SetTikTokOAuth(fakeTikTokAuthLinker{})
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 601, FirstName: "Nia", LanguageCode: "en"}
	_, client := seedBrand(t, uc, clients, tgUser)

	if err := uc.startTikTokWizard(ctx, 601, tgUser, client.ID); err != nil {
		t.Fatalf("startTikTokWizard: %v", err)
	}

	if len(tg.rowsHistory) != 1 {
		t.Fatalf("expected one authorization keyboard, got %v", tg.rowsHistory)
	}
	rows := tg.rowsHistory[0]
	if len(rows) != 1 || len(rows[0]) != 1 {
		t.Fatalf("unexpected rows: %v", rows)
	}
	if got := rows[0][0].URL; got != "https://tiktok.example/authorize" {
		t.Fatalf("authorization URL = %q", got)
	}
	if joined := strings.Join(tg.messages, " "); strings.Contains(joined, "reviews the app") {
		t.Fatalf("stale review notice still sent: %q", joined)
	}
}
