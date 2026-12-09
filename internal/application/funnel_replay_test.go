package application

import (
	"context"
	"fmt"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// TestReplayChurnedRussianUser replays the exact message sequence of a real
// user who registered, created a brand, and left (telegram id 5710059617 on
// 2026-12-04). It is a regression harness, not an assertion about copy: it
// prints the transcript so a funnel change can be diffed against what the user
// actually saw.
//
// Run with: go test ./internal/application -run TestReplayChurnedRussianUser -v
func TestReplayChurnedRussianUser(t *testing.T) {
	llm := &fakeIdeasLLM{}
	uc, tg, clients, postDrafts, _, users, _ := newActivationBot(t, llm)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 5710059617, FirstName: "Vitalii", LanguageCode: "ru"}

	dump := func(step string) {
		t.Logf("\n=== after %q (%d bot messages) ===", step, len(tg.messages))
		for i, m := range tg.messages {
			t.Logf("  [%d] %s", i, truncate(m, 220))
		}
		tg.messages = nil
	}

	// 1. /start
	if err := uc.HandleStart(ctx, 5710059617, tgUser, ""); err != nil {
		t.Fatalf("start: %v", err)
	}
	dump("/start")

	// 2. "✍️ Создать пост" — a main-menu reply button.
	if err := uc.HandleCreatePostCommand(ctx, 5710059617, tgUser); err != nil {
		t.Fatalf("create post: %v", err)
	}
	dump("Создать пост")

	// 3. "Новый клиент" — starts the brand wizard.
	if err := uc.HandleNewClientButton(ctx, 5710059617, tgUser); err != nil {
		t.Fatalf("new client: %v", err)
	}
	dump("Новый клиент")

	// 4. The wizard answers, in the order the user sent them.
	for _, answer := range []string{"Real estate", "привлечение клиентов", "instagram tiktok", "en and russian"} {
		handled, err := uc.HandleWizardText(ctx, 5710059617, answer)
		if err != nil {
			t.Fatalf("wizard text %q: %v", answer, err)
		}
		t.Logf("answer %q handled=%v", answer, handled)
	}
	dump("brand wizard answers")

	// 5. "25" — the user meant twenty-five posts. No wizard is active, so the
	// dispatcher falls through to HandleUnrecognizedText, which is where the
	// old bot answered "Could not get a valid response for: 25".
	handled, err := uc.HandleWizardText(ctx, 5710059617, "25")
	if err != nil {
		t.Fatalf("wizard text 25: %v", err)
	}
	t.Logf("\n>>> \"25\" handled by wizard = %v", handled)
	if !handled {
		if err := uc.HandleUnrecognizedText(ctx, 5710059617, tgUser, "25"); err != nil {
			t.Fatalf("unrecognized 25: %v", err)
		}
	}
	t.Logf(">>> llm calls after \"25\": %d", llm.calls)
	dump("25")

	// Final state.
	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get user: %v", err)
	}
	list, err := clients.ListByUserID(ctx, user.ID)
	if err != nil {
		t.Fatalf("list clients: %v", err)
	}
	t.Logf("\n>>> FINAL: clients=%d llmCalls=%d", len(list), llm.calls)
	for _, c := range list {
		t.Logf("    brand %d: name=%q material=%q goals=%q platform=%q lang=%q",
			c.ID, c.Name, c.Material, c.Goals, c.Platform, c.Language)
		drafts, err := postDrafts.ListByClientID(ctx, c.ID)
		if err != nil {
			t.Fatalf("list drafts: %v", err)
		}
		t.Logf("    drafts for brand %d: %d", c.ID, len(drafts))
	}
	_ = users
	_ = i18n.Default
	_ = domain.ClientStatusActive
	_ = ports.InlineButton{}
	_ = fmt.Sprintf
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

// TestReplayUnrecognizedNumber shows what a bare "25" gets when no wizard is
// active — the dispatcher's last resort.
func TestReplayUnrecognizedNumber(t *testing.T) {
	llm := &fakeIdeasLLM{}
	uc, tg, _, _, _, _, _ := newActivationBot(t, llm)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 5710059617, FirstName: "Vitalii", LanguageCode: "ru"}
	if err := uc.HandleStart(ctx, 5710059617, tgUser, ""); err != nil {
		t.Fatalf("start: %v", err)
	}
	tg.messages = nil
	if err := uc.HandleUnrecognizedText(ctx, 5710059617, tgUser, "25"); err != nil {
		t.Fatalf("unrecognized: %v", err)
	}
	for i, m := range tg.messages {
		t.Logf("reply[%d]: %s", i, truncate(m, 300))
	}
}
