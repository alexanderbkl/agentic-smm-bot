package application

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// batchLLMProvider returns three deterministic variations per call and can be
// told to fail on a given call index, so the batch loop's partial-success path
// is exercised for real.
type batchLLMProvider struct {
	calls      int
	failOnCal  int
	sysprompts []string
}

func (b *batchLLMProvider) GeneratePostIdeas(ctx context.Context, req ports.PostIdeasRequest) (*ports.PostIdeasResponse, error) {
	b.calls++
	b.sysprompts = append(b.sysprompts, req.ClientSystemPrompt)
	if b.failOnCal > 0 && b.calls == b.failOnCal {
		return nil, errors.New("provider exploded")
	}
	cost := 0.02
	var variations [3]ports.PostVariation
	for i := range variations {
		n := b.calls*3 + i
		variations[i] = ports.PostVariation{
			Caption:          "caption " + strings.Repeat("x", 1) + string(rune('a'+i)) + "#" + string(rune('0'+b.calls)),
			Hashtags:         []string{"#one", "#two"},
			ImagePrompt:      "image prompt",
			CaptionInstagram: "ig",
			CaptionTikTok:    "tt",
			CaptionLinkedIn:  "li",
		}
		_ = n
	}
	return &ports.PostIdeasResponse{Variations: variations, CostUSD: &cost}, nil
}

func (b *batchLLMProvider) ExplainModeration(ctx context.Context, req ports.ModerationExplanationRequest) (string, error) {
	return "", nil
}

func (b *batchLLMProvider) ModifyPostIdea(ctx context.Context, systemPrompt, originalText, userInstructions string) (*ports.PostVariation, error) {
	return nil, errors.New("not implemented")
}

func (b *batchLLMProvider) GenerateMotionPrompt(ctx context.Context, imagePrompt, postContext, imageURL string) (string, string, error) {
	return "", "", nil
}

func (b *batchLLMProvider) GenerateNewsjackIdeas(ctx context.Context, systemPrompt, trendInput, language string) (*ports.PostIdeasResponse, error) {
	return nil, errors.New("not implemented")
}

func (b *batchLLMProvider) CritiqueDraft(ctx context.Context, clientProfile, draftText string, draftImage []byte, language string) (*ports.DraftCritique, error) {
	return nil, errors.New("not implemented")
}

func (b *batchLLMProvider) RunVideoTask(ctx context.Context, req ports.VideoTaskRequest) (*ports.VideoTaskResponse, error) {
	return nil, errors.New("not implemented")
}

func TestParseBatchPostCount(t *testing.T) {
	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{"10", 10, true},
		{" 25 ", 25, true},
		{"2", 2, true},
		{"30", 30, true},
		{"1", 0, false},
		{"31", 0, false},
		{"0", 0, false},
		{"10 ideas para vender", 0, false},
		{"diez", 0, false},
		{"", 0, false},
		{"/skip", 0, false},
	}
	for _, c := range cases {
		got, ok := parseBatchPostCount(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("parseBatchPostCount(%q) = (%d, %v), want (%d, %v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

// savedDrafts returns the fake's drafts in creation order.
func savedDrafts(repo *fakePostDraftRepository) []domain.PostDraft {
	out := make([]domain.PostDraft, 0, len(repo.draftsByID))
	for id := int64(1); id <= repo.nextID; id++ {
		if d, ok := repo.draftsByID[id]; ok {
			out = append(out, *d)
		}
	}
	return out
}

func batchTestUseCase(t *testing.T, llm ports.LLMProvider) (*BotUseCase, *fakeTelegramSender, *fakePostDraftRepository) {
	t.Helper()
	uc, tg, _, drafts, _, _, _ := newTestBotUseCase(t)
	uc.llmProviders = map[string]ports.LLMProvider{ports.LLMProviderOpenAI: llm}
	return uc, tg, drafts
}

func TestStartBatchPostsCreatesRequestedDrafts(t *testing.T) {
	llm := &batchLLMProvider{}
	uc, tg, drafts := batchTestUseCase(t, llm)
	uc.syncAsyncMediaGeneration = true

	state := &postWizardState{
		userID:      42,
		clientID:    7,
		clientName:  "Soc",
		sysprompt:   "you are a brand",
		lang:        i18n.Language("en"),
		contentLang: "en",
		llm:         ports.LLMProviderOpenAI,
	}

	if err := uc.startBatchPosts(context.Background(), 123, state, 10); err != nil {
		t.Fatalf("startBatchPosts: %v", err)
	}

	if llm.calls != 4 {
		t.Fatalf("llm calls = %d, want 4 (3 posts per call for 10 posts)", llm.calls)
	}
	if got := len(savedDrafts(drafts)); got != 10 {
		t.Fatalf("drafts saved = %d, want 10", got)
	}
	for i, d := range savedDrafts(drafts) {
		if d.ClientID != 7 || d.UserID != 42 {
			t.Fatalf("draft %d has client/user %d/%d", i, d.ClientID, d.UserID)
		}
		if d.Status != "draft" {
			t.Fatalf("draft %d status = %q", i, d.Status)
		}
		if d.Caption == "" || d.ImagePrompt == "" {
			t.Fatalf("draft %d lost its content", i)
		}
	}

	joined := strings.Join(tg.messages, "\n")
	if !strings.Contains(joined, "10 draft") {
		t.Fatalf("completion message does not mention 10 drafts: %q", joined)
	}
	// The second and later calls must ask for a different angle so the batch
	// does not produce the same three posts over and over.
	if !strings.Contains(llm.sysprompts[1], "variation set 2 of 4") {
		t.Fatalf("second call missing angle instruction: %q", llm.sysprompts[1])
	}
}

func TestStartBatchPostsKeepsDraftsWhenProviderFails(t *testing.T) {
	llm := &batchLLMProvider{failOnCal: 2}
	uc, tg, drafts := batchTestUseCase(t, llm)

	state := &postWizardState{
		userID:      1,
		clientID:    3,
		sysprompt:   "brand",
		lang:        i18n.Language("en"),
		contentLang: "en",
		llm:         ports.LLMProviderOpenAI,
	}

	if err := uc.startBatchPosts(context.Background(), 9, state, 9); err != nil {
		t.Fatalf("startBatchPosts: %v", err)
	}
	if got := len(savedDrafts(drafts)); got != 3 {
		t.Fatalf("drafts saved = %d, want the 3 from the first call", got)
	}
	joined := strings.Join(tg.messages, "\n")
	if !strings.Contains(joined, "Saved 3 of 9") {
		t.Fatalf("partial message missing: %q", joined)
	}
}

func TestStartBatchPostsTellsUserWhenNothingWasGenerated(t *testing.T) {
	llm := &batchLLMProvider{failOnCal: 1}
	uc, tg, drafts := batchTestUseCase(t, llm)

	state := &postWizardState{
		userID: 2, clientID: 4, sysprompt: "brand", lang: i18n.Language("en"),
		contentLang: "en", llm: ports.LLMProviderOpenAI,
	}

	if err := uc.startBatchPosts(context.Background(), 5, state, 6); err != nil {
		t.Fatalf("startBatchPosts: %v", err)
	}
	if n := len(savedDrafts(drafts)); n != 0 {
		t.Fatalf("drafts = %d, want 0", n)
	}
	joined := strings.Join(tg.messages, "\n")
	if !strings.Contains(joined, "Couldn't generate the posts") {
		t.Fatalf("failure message missing: %q", joined)
	}
}

// draftFromVariation is shared with the single-pick flow; a regression there
// would silently drop platform captions.
func TestDraftFromVariationCarriesPlatformCaptions(t *testing.T) {
	cost := 0.03
	v := ports.PostVariation{
		Caption: "generic", Hashtags: []string{"#a", "#b"}, ImagePrompt: "prompt",
		CaptionInstagram: "ig", CaptionTikTok: "tt", CaptionLinkedIn: "li",
	}
	d := draftFromVariation(1, 2, v, 1, &cost, "openai")
	if d.Caption != "generic" || d.Hashtags != "#a #b" || d.ImagePrompt != "prompt" {
		t.Fatalf("unexpected draft: %+v", d)
	}
	if d.CaptionInstagram != "ig" || d.CaptionTikTok != "tt" || d.CaptionLinkedIn != "li" {
		t.Fatalf("platform captions dropped: %+v", d)
	}
	if d.LLMProvider == nil || *d.LLMProvider != "openai" {
		t.Fatalf("llm provider not recorded")
	}
	if d.Variation != 1 || d.Status != "draft" || d.ClientID != 2 || d.UserID != 1 {
		t.Fatalf("unexpected identity fields: %+v", d)
	}
	if d.CostUSD == nil || *d.CostUSD != 0.03 {
		t.Fatalf("cost not copied")
	}
}

var _ = domain.PostDraft{}
