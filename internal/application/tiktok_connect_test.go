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

// Tapping "Connect TikTok" while TikTok reviews the app must explain the
// state instead of sending the user into an authorization flow that fails.
func TestConnectTikTokExplainsReviewPause(t *testing.T) {
	uc, tg, clients, _, _, _, _ := newActivationBot(t, &fakeIdeasLLM{})
	uc.SetTikTokOAuth(fakeTikTokAuthLinker{})
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 601, FirstName: "Nia", LanguageCode: "en"}
	_, client := seedBrand(t, uc, clients, tgUser)

	if err := uc.startTikTokWizard(ctx, 601, tgUser, client.ID); err != nil {
		t.Fatalf("startTikTokWizard: %v", err)
	}

	if len(tg.messages) != 1 {
		t.Fatalf("expected one message, got %q", tg.messages)
	}
	if !strings.Contains(tg.messages[0], "TikTok reviews the app") {
		t.Fatalf("message does not explain the review: %q", tg.messages[0])
	}
	if len(tg.rowsHistory) != 0 {
		t.Fatalf("no authorization button should be offered, got %v", tg.rowsHistory)
	}
}
