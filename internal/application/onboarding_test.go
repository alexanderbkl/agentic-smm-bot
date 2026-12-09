package application

import (
	"context"
	"strings"
	"testing"
)

// A brand-new Telegram user must get one concrete next step, not just an
// eleven-button menu. Without a client the bot cannot generate anything, so a
// user who never creates a brand never sees the product work.
func TestStartNewUserGetsOnboardingCTA(t *testing.T) {
	uc, tg, _, _, _, _, _ := newTestBotUseCaseWithImageProvider(t)
	tgUser := TelegramUser{TelegramID: 777, FirstName: "Nia", LanguageCode: "en"}

	if err := uc.HandleStart(context.Background(), 777, tgUser, "lp_reddit"); err != nil {
		t.Fatalf("HandleStart: %v", err)
	}

	if len(tg.rowsHistory) != 1 {
		t.Fatalf("want exactly one inline keyboard (the onboarding CTA), got %d", len(tg.rowsHistory))
	}
	rows := tg.rowsHistory[0]
	if len(rows) != 1 || len(rows[0]) != 1 {
		t.Fatalf("want a single inline button, got %#v", rows)
	}
	if got := rows[0][0].CallbackData; got != cbNewClient {
		t.Fatalf("onboarding button callback = %q, want %q", got, cbNewClient)
	}

	last := tg.messages[len(tg.messages)-1]
	if !strings.Contains(last, "$1") {
		t.Fatalf("onboarding message should mention the $1 credit, got %q", last)
	}
}

// Returning users must not be pushed through onboarding again.
func TestStartReturningUserSkipsOnboarding(t *testing.T) {
	uc, tg, _, _, _, _, _ := newTestBotUseCaseWithImageProvider(t)
	tgUser := TelegramUser{TelegramID: 778, FirstName: "Sam", LanguageCode: "en"}
	ctx := context.Background()

	if err := uc.HandleStart(ctx, 778, tgUser, ""); err != nil {
		t.Fatalf("first HandleStart: %v", err)
	}
	if len(tg.rowsHistory) != 1 {
		t.Fatalf("first start should send the CTA, got %d keyboards", len(tg.rowsHistory))
	}

	if err := uc.HandleStart(ctx, 778, tgUser, ""); err != nil {
		t.Fatalf("second HandleStart: %v", err)
	}
	if len(tg.rowsHistory) != 1 {
		t.Fatalf("returning user got a second onboarding CTA (%d keyboards)", len(tg.rowsHistory))
	}
}

// The onboarding button must actually start the client wizard.
func TestOnboardingCallbackStartsClientWizard(t *testing.T) {
	uc, tg, _, _, _, _, _ := newTestBotUseCaseWithImageProvider(t)
	tgUser := TelegramUser{TelegramID: 779, FirstName: "Leo", LanguageCode: "en"}
	ctx := context.Background()

	if err := uc.HandleStart(ctx, 779, tgUser, ""); err != nil {
		t.Fatalf("HandleStart: %v", err)
	}
	before := len(tg.messages)
	if err := uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 779, TelegramUser: tgUser, Data: cbNewClient}); err != nil {
		t.Fatalf("callback: %v", err)
	}
	if len(tg.messages) <= before {
		t.Fatal("client wizard did not prompt for the first field")
	}
	if !strings.Contains(tg.messages[len(tg.messages)-1], "What do you post about") {
		t.Fatalf("expected the one-question wizard prompt, got %q", tg.messages[len(tg.messages)-1])
	}
}

// "Create Post" with no clients used to be a dead-end sentence. It now offers
// the same one-tap path into the wizard.
func TestClientListEmptyOffersOnboardingCTA(t *testing.T) {
	uc, tg, _, _, _, _, _ := newTestBotUseCaseWithImageProvider(t)
	tgUser := TelegramUser{TelegramID: 780, FirstName: "Ivy", LanguageCode: "en"}

	if err := uc.HandleMyClientsButton(context.Background(), 780, tgUser); err != nil {
		t.Fatalf("HandleMyClientsButton: %v", err)
	}
	if len(tg.rowsHistory) != 1 {
		t.Fatalf("want an inline CTA when there are no clients, got %d keyboards", len(tg.rowsHistory))
	}
	if got := tg.rowsHistory[0][0][0].CallbackData; got != cbNewClient {
		t.Fatalf("empty-list button callback = %q, want %q", got, cbNewClient)
	}
}

// Completing the brand wizard must end on one obvious action — generate the
// first posts — rather than a 17-button menu.
func TestWizardCompletionOffersFirstPosts(t *testing.T) {
	uc, tg, _, _, _, _, _ := newTestBotUseCaseWithImageProvider(t)
	tgUser := TelegramUser{TelegramID: 781, FirstName: "Rui", LanguageCode: "en"}
	ctx := context.Background()

	if err := uc.HandleStart(ctx, 781, tgUser, ""); err != nil {
		t.Fatalf("HandleStart: %v", err)
	}
	if err := uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 781, TelegramUser: tgUser, Data: cbNewClient}); err != nil {
		t.Fatalf("start wizard: %v", err)
	}

	// One answer now completes the brand: 35 of 56 registered users never
	// sent the six messages the five-question wizard required.
	handled, err := uc.HandleWizardText(ctx, 781, "specialty coffee in Barcelona")
	if err != nil {
		t.Fatalf("wizard answer: %v", err)
	}
	if !handled {
		t.Fatal("the single wizard answer was not handled")
	}

	if len(tg.rowsHistory) == 0 {
		t.Fatal("no inline keyboard after the wizard finished")
	}
	rows := tg.rowsHistory[len(tg.rowsHistory)-1]
	first := rows[0][0]
	if !strings.HasPrefix(first.CallbackData, cbClientGenerate+":") {
		t.Fatalf("first action after brand creation = %q, want %s:<id>", first.CallbackData, cbClientGenerate)
	}

	last := tg.messages[len(tg.messages)-1]
	if !strings.Contains(last, "specialty coffee in Barcelona") {
		t.Fatalf("nudge should name the new brand, got %q", last)
	}
}

// Creating a brand must end in generated content, not in a button the user has
// to press: every organic user who stalled did it right here, on the nudge.
func TestWizardCompletionGeneratesFirstPostWithoutATap(t *testing.T) {
	uc, tg, _, _, _, _, _ := newTestBotUseCaseWithImageProvider(t)
	uc.llm = &batchLLMProvider{}
	uc.syncAsyncMediaGeneration = true
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 782, FirstName: "Ana", LanguageCode: "en"}

	if err := uc.HandleStart(ctx, 782, tgUser, ""); err != nil {
		t.Fatalf("HandleStart: %v", err)
	}
	if err := uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 782, TelegramUser: tgUser, Data: cbNewClient}); err != nil {
		t.Fatalf("start wizard: %v", err)
	}
	for i, answer := range []string{"Rosy Coffee", "specialty coffee", "sell beans", "instagram", "en"} {
		if _, err := uc.HandleWizardText(ctx, 782, answer); err != nil {
			t.Fatalf("field %d: %v", i, err)
		}
	}

	joined := strings.Join(tg.messages, "\n")
	if !strings.Contains(joined, "First post") {
		t.Fatalf("first generation was not started, messages: %q", joined)
	}
	if !strings.Contains(joined, "Variation 1") {
		t.Fatalf("no variations were sent, messages: %q", joined)
	}
	for _, rows := range tg.rowsHistory {
		if len(rows) > 0 && strings.HasPrefix(rows[0][0].CallbackData, cbClientGenerate+":") {
			t.Fatalf("user was asked to tap %q instead of getting content", rows[0][0].CallbackData)
		}
	}
}
