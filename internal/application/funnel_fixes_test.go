package application

import (
	"context"
	"strings"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// These tests pin the three dead ends found by replaying the real churn
// sequences from 2026-12-03/04 (see funnel_replay_test.go). Each one cost a
// registered user with $1 of credit who never generated a saved post.

// A bare number typed outside the post wizard must produce a reply. The old
// handler answered "Could not get a valid response for: 25", which was the last
// message user 5710059617 ever received.
func TestBareNumberOffersBatchInsteadOfErroring(t *testing.T) {
	llm := &fakeIdeasLLM{}
	uc, tg, clients, _, _, _, _ := newActivationBot(t, llm)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 5710059617, FirstName: "Vitalii", LanguageCode: "ru"}
	_, client := seedBrand(t, uc, clients, tgUser)

	tg.messages = nil
	if err := uc.HandleUnrecognizedText(ctx, 5710059617, tgUser, "25"); err != nil {
		t.Fatalf("HandleUnrecognizedText: %v", err)
	}

	if len(tg.messages) == 0 {
		t.Fatal("a bare number got no reply at all")
	}
	joined := strings.Join(tg.messages, "\n")
	if strings.Contains(joined, "корректный ответ") || strings.Contains(joined, "valid response") {
		t.Fatalf("developer-facing error leaked to the user: %q", joined)
	}
	if !strings.Contains(joined, "25") || !strings.Contains(joined, client.Name) {
		t.Fatalf("expected an offer naming the count and the brand, got %q", joined)
	}
	// No generation yet: the offer must not spend credit before a tap.
	if llm.calls != 0 {
		t.Fatalf("GeneratePostIdeas ran %d times before confirmation, want 0", llm.calls)
	}
	// The offer must carry a confirm button wired to the batch callback.
	var found bool
	for _, rows := range tg.rowsHistory {
		for _, row := range rows {
			for _, b := range row {
				if strings.HasPrefix(b.CallbackData, cbBatchConfirm+":25:") {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatalf("no %s button in %v", cbBatchConfirm, tg.rowsHistory)
	}
}

// Confirming the offer generates exactly the requested number of drafts.
func TestBatchConfirmButtonGeneratesRequestedCount(t *testing.T) {
	llm := &fakeIdeasLLM{}
	uc, tg, clients, postDrafts, _, _, _ := newActivationBot(t, llm)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 5710059617, FirstName: "Vitalii", LanguageCode: "ru"}
	_, client := seedBrand(t, uc, clients, tgUser)
	tg.messages = nil

	cb := CallbackQuery{
		ID:           "1",
		ChatID:       5710059617,
		MessageID:    10,
		TelegramUser: tgUser,
		Data:         cbBatchConfirm + ":7:" + itoa(client.ID),
	}
	if err := uc.HandleCallbackQuery(ctx, cb); err != nil {
		t.Fatalf("HandleCallbackQuery: %v", err)
	}

	drafts, err := postDrafts.ListByClientID(ctx, client.ID)
	if err != nil {
		t.Fatalf("list drafts: %v", err)
	}
	if len(drafts) != 7 {
		t.Fatalf("drafts = %d, want 7", len(drafts))
	}
	// 7 posts = 3 LLM calls of 3 variations (the last call over-produces one
	// variation, which is dropped).
	if llm.calls != 3 {
		t.Fatalf("GeneratePostIdeas calls = %d, want 3", llm.calls)
	}
}

// "Create Post" with no brand must start the brand wizard, not answer "you have
// no clients, press New Client" — the dead end user 5880295525 hit.
func TestCreatePostWithoutBrandStartsWizard(t *testing.T) {
	llm := &fakeIdeasLLM{}
	uc, tg, _, _, _, _, _ := newActivationBot(t, llm)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 5880295525, FirstName: "Saeed", LanguageCode: "en"}

	tg.messages = nil
	if err := uc.HandleCreatePostCommand(ctx, 5880295525, tgUser); err != nil {
		t.Fatalf("HandleCreatePostCommand: %v", err)
	}
	joined := strings.Join(tg.messages, "\n")
	if strings.Contains(joined, "no clients") || strings.Contains(joined, "нет клиентов") {
		t.Fatalf("still dead-ends on a client list: %q", joined)
	}
	// The wizard's first question is the brand name.
	if !strings.Contains(joined, "О чём вы публикуете") && !strings.Contains(strings.ToLower(joined), "what do you post about") {
		t.Fatalf("expected the brand wizard's first question, got %q", joined)
	}
	if _, ok := uc.getWizard(5880295525); !ok {
		t.Fatal("no wizard state was started")
	}
}

// The first generated post is persisted, so a new user owns a draft even if they
// never tap anything. Ten of the eleven users who saw variations saved none.
func TestFirstPostIsSavedAutomatically(t *testing.T) {
	llm := &fakeIdeasLLM{}
	uc, tg, clients, postDrafts, _, _, _ := newActivationBot(t, llm)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 501, FirstName: "Nia", LanguageCode: "en"}
	_, client := seedBrand(t, uc, clients, tgUser)

	if err := uc.startFirstPostGeneration(ctx, 501, client, "en"); err != nil {
		t.Fatalf("startFirstPostGeneration: %v", err)
	}

	drafts, err := postDrafts.ListByClientID(ctx, client.ID)
	if err != nil {
		t.Fatalf("list drafts: %v", err)
	}
	if len(drafts) != 1 {
		t.Fatalf("drafts = %d, want 1 auto-saved", len(drafts))
	}
	if drafts[0].Caption != "first caption" {
		t.Fatalf("auto-saved the wrong variation: %q", drafts[0].Caption)
	}
	if !strings.Contains(strings.Join(tg.messages, "\n"), "saved as a draft") {
		t.Fatalf("user was not told the draft exists: %q", tg.messages)
	}

	// Tapping "Save" on variation 1 must reuse that row, not duplicate it.
	cb := CallbackQuery{
		ID:           "2",
		ChatID:       501,
		MessageID:    11,
		TelegramUser: tgUser,
		Data:         cbPostSave + ":0:" + itoa(client.ID),
	}
	if err := uc.HandleCallbackQuery(ctx, cb); err != nil {
		t.Fatalf("save variation 0: %v", err)
	}
	drafts, err = postDrafts.ListByClientID(ctx, client.ID)
	if err != nil {
		t.Fatalf("list drafts: %v", err)
	}
	if len(drafts) != 1 {
		t.Fatalf("re-saving variation 1 duplicated the draft: %d rows", len(drafts))
	}
	_ = domain.PostDraft{}
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// Onboarding must end on "connect an account", not on a draft with no way to
// publish it. 0 of 56 registered users ever reached the publishing screen while
// the connect buttons sat at rows 14-16 of the 17-button brand menu.
func TestFirstPostSavedOffersConnectStep(t *testing.T) {
	llm := &fakeIdeasLLM{}
	uc, tg, clients, _, _, _, _ := newActivationBot(t, llm)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 601, FirstName: "Ana", LanguageCode: "en"}
	_, client := seedBrand(t, uc, clients, tgUser)

	if err := uc.startFirstPostGeneration(ctx, 601, client, "en"); err != nil {
		t.Fatalf("startFirstPostGeneration: %v", err)
	}

	if len(tg.rowsHistory) == 0 {
		t.Fatal("the saved-draft message carried no buttons")
	}
	last := tg.rowsHistory[len(tg.rowsHistory)-1]
	var hasConnect, hasView bool
	for _, row := range last {
		for _, b := range row {
			if strings.HasPrefix(b.CallbackData, cbClientConnectTikTok+":") {
				hasConnect = true
			}
			if strings.HasPrefix(b.CallbackData, cbClientPosts+":") {
				hasView = true
			}
		}
	}
	if !hasConnect {
		t.Fatalf("no connect-TikTok button in the first-saved keyboard: %v", last)
	}
	if !hasView {
		t.Fatalf("no view-posts button in the first-saved keyboard: %v", last)
	}

	// A brand that already publishes should not be nagged again.
	client.TikTokOpenID = strPtr("open-1")
	client.TikTokAccessToken = strPtr("tok-1")
	tg.rowsHistory = nil
	if err := uc.sendFirstPostSaved(ctx, 601, "en", *client); err != nil {
		t.Fatalf("sendFirstPostSaved: %v", err)
	}
	for _, row := range tg.rowsHistory[0] {
		for _, b := range row {
			if strings.HasPrefix(b.CallbackData, cbClientConnectTikTok+":") {
				t.Fatal("offered to connect TikTok to a brand that already has it")
			}
		}
	}
}

func strPtr(s string) *string { return &s }

// fakeSupportRepo captures the request the Instagram connect flow files.
type fakeSupportRepo struct {
	created []string
	nextID  int64
}

func (f *fakeSupportRepo) Create(_ context.Context, _ int64, message string) (*domain.SupportRequest, error) {
	f.nextID++
	f.created = append(f.created, message)
	return &domain.SupportRequest{ID: f.nextID, Message: message}, nil
}
func (f *fakeSupportRepo) List(context.Context, string, int, int) ([]domain.SupportRequest, int64, error) {
	return nil, 0, nil
}
func (f *fakeSupportRepo) Get(context.Context, int64) (*domain.SupportRequest, error) {
	return nil, domain.ErrSupportRequestNotFound
}
func (f *fakeSupportRepo) SetStatus(context.Context, int64, string, string) error { return nil }

// Adding an account to the Meta app is the owner's job, so "Connect Instagram"
// must end in a request to the owner rather than a demand for a token the user
// cannot generate.
func TestInstagramConnectFilesRequestForTheOwner(t *testing.T) {
	llm := &fakeIdeasLLM{}
	uc, tg, clients, _, _, _, _ := newActivationBot(t, llm)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 701, Username: "ana", FirstName: "Ana", LanguageCode: "en"}
	_, client := seedBrand(t, uc, clients, tgUser)

	support := &fakeSupportRepo{}
	uc.SetSupportRepository(support)

	if err := uc.startInstagramWizard(ctx, 701, tgUser, client.ID); err != nil {
		t.Fatalf("startInstagramWizard: %v", err)
	}
	if _, err := uc.HandleWizardText(ctx, 701, "17841400000000000"); err != nil {
		t.Fatalf("account id: %v", err)
	}
	if len(support.created) != 0 {
		t.Fatal("a request was filed before the user asked for one")
	}

	if err := uc.HandleCallbackQuery(ctx, CallbackQuery{
		ChatID: 701, TelegramUser: tgUser, Data: cbInstaAuthRequest,
	}); err != nil {
		t.Fatalf("request authorization: %v", err)
	}
	if len(support.created) != 1 {
		t.Fatalf("support requests = %d, want 1", len(support.created))
	}
	body := support.created[0]
	for _, want := range []string{"17841400000000000", client.Name, "ana"} {
		if !strings.Contains(body, want) {
			t.Fatalf("request body missing %q: %q", want, body)
		}
	}
	if _, ok := uc.getInstagramWizard(701); ok {
		t.Fatal("the wizard should be cleared once the request is filed")
	}
	if !strings.Contains(strings.Join(tg.messages, "\n"), "Request #1") {
		t.Fatalf("user was not told the request was sent: %q", tg.messages)
	}
}
