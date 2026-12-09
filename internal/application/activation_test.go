package application

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/imagestore"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// fakeIdeasLLM returns a fixed set of three variations so activation tests
// can assert the whole first-post path without an external provider.
type fakeIdeasLLM struct {
	calls   int
	lastReq ports.PostIdeasRequest
}

func (f *fakeIdeasLLM) GeneratePostIdeas(_ context.Context, req ports.PostIdeasRequest) (*ports.PostIdeasResponse, error) {
	f.calls++
	f.lastReq = req
	return &ports.PostIdeasResponse{Variations: [3]ports.PostVariation{
		{Caption: "first caption", Hashtags: []string{"#one"}, ImagePrompt: "image one"},
		{Caption: "second caption", Hashtags: []string{"#two"}, ImagePrompt: "image two"},
		{Caption: "third caption", Hashtags: []string{"#three"}, ImagePrompt: "image three"},
	}}, nil
}

func (f *fakeIdeasLLM) ExplainModeration(context.Context, ports.ModerationExplanationRequest) (string, error) {
	return "", nil
}
func (f *fakeIdeasLLM) ModifyPostIdea(context.Context, string, string, string) (*ports.PostVariation, error) {
	return nil, nil
}
func (f *fakeIdeasLLM) GenerateMotionPrompt(context.Context, string, string, string) (string, string, error) {
	return "", "", nil
}
func (f *fakeIdeasLLM) GenerateNewsjackIdeas(context.Context, string, string, string) (*ports.PostIdeasResponse, error) {
	return nil, nil
}
func (f *fakeIdeasLLM) CritiqueDraft(context.Context, string, string, []byte, string) (*ports.DraftCritique, error) {
	return nil, nil
}
func (f *fakeIdeasLLM) RunVideoTask(context.Context, ports.VideoTaskRequest) (*ports.VideoTaskResponse, error) {
	return nil, nil
}

func newActivationBot(t *testing.T, llm ports.LLMProvider) (*BotUseCase, *fakeTelegramSender, *fakeClientRepository, *fakePostDraftRepository, *fakeGeneratedImageRepository, *fakeUserRepository, *fakeImageProvider) {
	t.Helper()

	store, err := imagestore.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("new image store: %v", err)
	}
	videoStore, err := imagestore.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("new video store: %v", err)
	}

	tg := &fakeTelegramSender{}
	users := newFakeUserRepository()
	clients := newFakeClientRepository()
	postDrafts := newFakePostDraftRepository()
	generatedImages := newFakeGeneratedImageRepository()
	generatedVideos := newFakeGeneratedVideoRepository()
	provider := &fakeImageProvider{}

	uc := NewBotUseCase(
		tg,
		fakeHealthRepository{},
		users,
		fakeUserMessageRepository{},
		clients,
		llm,
		postDrafts,
		map[string]ports.ImageProvider{ports.ImageProviderDALLE: provider},
		"",
		generatedImages,
		store,
		map[string]ports.VideoProvider{},
		generatedVideos,
		videoStore,
		nil,
		nil,
		&fakeJobEnqueuer{},
		nil,
		"",
	)
	uc.syncAsyncMediaGeneration = true

	return uc, tg, clients, postDrafts, generatedImages, users, provider
}

func seedBrand(t *testing.T, uc *BotUseCase, clients *fakeClientRepository, tgUser TelegramUser) (*domain.User, *domain.Client) {
	t.Helper()
	user, _, err := uc.getOrCreateUser(context.Background(), tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	client := &domain.Client{
		ID:       1,
		UserID:   user.ID,
		Name:     "Rosy Coffee",
		Material: "specialty coffee",
		Goals:    "sell beans online",
		Platform: "instagram",
		Language: "en",
		Status:   domain.ClientStatusActive,
	}
	clients.clientsByID[client.ID] = client
	return user, client
}

// The first generation must not ask a brand-new user to choose an LLM and
// type a topic: one tap from "brand ready" to three variations.
func TestFirstPostGenerationSkipsProviderAndTopic(t *testing.T) {
	llm := &fakeIdeasLLM{}
	uc, tg, clients, postDrafts, _, _, _ := newActivationBot(t, llm)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 501, FirstName: "Nia", LanguageCode: "en"}
	_, client := seedBrand(t, uc, clients, tgUser)

	if err := uc.sendClientGenerate(ctx, 501, tgUser, client.ID); err != nil {
		t.Fatalf("sendClientGenerate: %v", err)
	}

	if llm.calls != 1 {
		t.Fatalf("GeneratePostIdeas calls = %d, want 1", llm.calls)
	}
	if llm.lastReq.UserTopic != "" {
		t.Fatalf("first generation should let AI choose the topic, got %q", llm.lastReq.UserTopic)
	}
	joined := strings.Join(tg.messages, "\n")
	if !strings.Contains(joined, "First post") {
		t.Fatalf("missing first-generation explanation, got messages: %q", tg.messages)
	}
	if strings.Contains(joined, "What topic") || strings.Contains(joined, "Which model") {
		t.Fatalf("first generation asked an unnecessary question: %q", tg.messages)
	}
	if !strings.Contains(joined, "Variation 1") {
		t.Fatalf("expected the three variations, got %q", tg.messages)
	}
	// The first post is persisted automatically: the funnel showed users
	// generating variations and saving none, so they left with nothing they
	// owned. See TestFirstPostIsSavedAutomatically.
	if drafts, _ := postDrafts.ListByClientID(ctx, client.ID); len(drafts) != 1 {
		t.Fatalf("first generation should auto-save exactly one draft, got %d", len(drafts))
	}
}

// /skip at a brand wizard step used to become the literal field value (brand
// names like "/skip"): it must apply a valid default instead.
func TestBrandWizardSkipUsesDefaults(t *testing.T) {
	uc, tg, clients, _, _, users, _ := newActivationBot(t, &fakeIdeasLLM{})
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 502, FirstName: "Sam", LanguageCode: "en"}

	if err := uc.HandleStart(ctx, 502, tgUser, ""); err != nil {
		t.Fatalf("HandleStart: %v", err)
	}
	if err := uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 502, TelegramUser: tgUser, Data: cbNewClient}); err != nil {
		t.Fatalf("start wizard: %v", err)
	}
	// The one-question wizard takes a single /skip for the description.
	handled, err := uc.HandleWizardText(ctx, 502, "/skip")
	if err != nil {
		t.Fatalf("skip: %v", err)
	}
	if !handled {
		t.Fatal("skip was not handled")
	}

	user := users.usersByTelegramID[502]
	if user == nil {
		t.Fatal("user was not created")
	}
	brands, err := clients.ListByUserID(ctx, user.ID)
	if err != nil {
		t.Fatalf("list clients: %v", err)
	}
	if len(brands) != 1 {
		t.Fatalf("expected 1 brand after one skip, got %d", len(brands))
	}
	got := brands[0]
	if got.Name != "My brand" || got.Material != "general content" ||
		got.Goals != "grow the audience and engagement" || got.Platform != "instagram tiktok" || got.Language != "en" {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	if strings.Contains(strings.Join(tg.messages, "\n"), "/skip\"") {
		t.Fatalf("a literal /skip leaked into a message: %q", tg.messages)
	}
}

// Saving a draft must surface the draft and its next actions instead of the
// old "Draft saved!" dead end.
func TestSaveDraftShowsNextActions(t *testing.T) {
	uc, tg, clients, postDrafts, _, _, _ := newActivationBot(t, &fakeIdeasLLM{})
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 503, FirstName: "Leo", LanguageCode: "en"}
	user, client := seedBrand(t, uc, clients, tgUser)

	uc.setGeneratedPostIdeas(503, &generatedPostIdeasState{
		userID:      user.ID,
		clientID:    client.ID,
		lang:        i18n.English,
		contentLang: "en",
		llm:         "openai",
		variations: [3]ports.PostVariation{
			{Caption: "a saved caption", Hashtags: []string{"#saved"}, ImagePrompt: "a cup of coffee"},
		},
	})

	if err := uc.savePostDraft(ctx, 503, tgUser, "0:1"); err != nil {
		t.Fatalf("savePostDraft: %v", err)
	}

	if drafts, _ := postDrafts.ListByClientID(ctx, client.ID); len(drafts) != 1 {
		t.Fatalf("expected the draft to be saved, got %d", len(drafts))
	}
	if len(tg.rowsHistory) == 0 {
		t.Fatal("expected action buttons after saving")
	}
	last := tg.rowsHistory[len(tg.rowsHistory)-1]
	var callbacks []string
	for _, row := range last {
		for _, b := range row {
			callbacks = append(callbacks, b.CallbackData)
		}
	}
	hasAddImage, hasEdit := false, false
	for _, cb := range callbacks {
		if strings.HasPrefix(cb, cbDraftImage+":") {
			hasAddImage = true
		}
		if strings.HasPrefix(cb, cbPostEdit+":") {
			hasEdit = true
		}
	}
	if !hasAddImage || !hasEdit {
		t.Fatalf("saved draft buttons = %v, want add-image and edit", callbacks)
	}
}

// Keeping an image used to reply only "Image kept": it must refresh the
// draft with its Publish/Schedule actions.
func TestKeepImageShowsPublishActions(t *testing.T) {
	uc, tg, clients, postDrafts, generatedImages, _, _ := newActivationBot(t, &fakeIdeasLLM{})
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 504, FirstName: "Ivy", LanguageCode: "en"}
	user, client := seedBrand(t, uc, clients, tgUser)

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Caption: "post with image", Status: "draft"}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}
	img := &domain.GeneratedImage{
		ClientID:       client.ID,
		UserID:         user.ID,
		PostDraftID:    &draft.ID,
		VariationIndex: 0,
		Provider:       ports.ImageProviderDALLE,
		Prompt:         "a cup",
		FilePath:       writeTempImageFile(t, t.TempDir()),
		Status:         domain.ImageStatusCached,
	}
	if err := generatedImages.Create(ctx, img); err != nil {
		t.Fatalf("create image: %v", err)
	}

	if err := uc.keepImage(ctx, 504, tgUser, "1"); err != nil {
		t.Fatalf("keepImage: %v", err)
	}

	if len(tg.rowsHistory) == 0 {
		t.Fatal("expected publish buttons after keeping the image")
	}
	var callbacks []string
	for _, row := range tg.rowsHistory[len(tg.rowsHistory)-1] {
		for _, b := range row {
			callbacks = append(callbacks, b.CallbackData)
		}
	}
	var hasPublish, hasSchedule bool
	for _, cb := range callbacks {
		if strings.HasPrefix(cb, cbPostPublish+":") {
			hasPublish = true
		}
		if strings.HasPrefix(cb, cbPostSchedule+":") {
			hasSchedule = true
		}
	}
	if !hasPublish || !hasSchedule {
		t.Fatalf("draft buttons = %v, want publish and schedule", callbacks)
	}
}

// A user who comes back after a break with a brand but no posts gets one tap
// that resumes the unfinished job.
func TestReturningUserWithUnfinishedBrandGetsNudge(t *testing.T) {
	uc, tg, clients, _, _, users, _ := newActivationBot(t, &fakeIdeasLLM{})
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 505, FirstName: "Rui", LanguageCode: "en"}

	if err := uc.HandleStart(ctx, 505, tgUser, ""); err != nil {
		t.Fatalf("first HandleStart: %v", err)
	}
	// Seed the brand directly: the wizard now auto-generates and auto-saves a
	// first post, so a brand with zero drafts only comes from a generation
	// that failed (or from before the auto-save existed) — which is exactly
	// the cohort this nudge is for.
	user := users.usersByTelegramID[505]
	if user == nil {
		t.Fatal("user was not created")
	}
	clients.clientsByID[1] = &domain.Client{
		ID: 1, UserID: user.ID, Name: "Rosy Coffee", Material: "coffee",
		Goals: "sell beans", Platform: "instagram", Language: "en",
		Status: domain.ClientStatusActive,
	}
	if user == nil {
		t.Fatal("user was not created")
	}
	if len(clients.clientsByID) != 1 {
		t.Fatalf("expected one brand, got %d", len(clients.clientsByID))
	}
	user.LastSeenAt = time.Now().Add(-7 * time.Hour)

	if err := uc.HandleStart(ctx, 505, tgUser, ""); err != nil {
		t.Fatalf("returning HandleStart: %v", err)
	}

	if len(tg.rowsHistory) == 0 {
		t.Fatal("expected an unfinished-brand nudge")
	}
	last := tg.rowsHistory[len(tg.rowsHistory)-1]
	if got := last[0][0].CallbackData; !strings.HasPrefix(got, cbClientGenerate+":") {
		t.Fatalf("nudge button = %q, want %s:<client>", got, cbClientGenerate)
	}
	if !strings.Contains(strings.Join(tg.messages, "\n"), "still has no posts") {
		t.Fatalf("missing nudge copy: %q", tg.messages)
	}
}

// /start payloads are the only per-channel signal the bot gets; they must
// survive on the user row for later funnel analysis.
func TestAcquisitionSourcePersistedOnSignup(t *testing.T) {
	uc, _, _, _, _, users, _ := newActivationBot(t, &fakeIdeasLLM{})
	ctx := context.Background()

	if err := uc.HandleStart(ctx, 506, TelegramUser{TelegramID: 506, LanguageCode: "en"}, "lp_botlist_nov24"); err != nil {
		t.Fatalf("HandleStart: %v", err)
	}
	if users.acquisitionSource != "lp_botlist_nov24" {
		t.Fatalf("acquisition source = %q, want lp_botlist_nov24", users.acquisitionSource)
	}

	// Referral payloads are recorded by the referral flow, not as a channel.
	if err := uc.HandleStart(ctx, 507, TelegramUser{TelegramID: 507, LanguageCode: "en"}, "ref_ABC123"); err != nil {
		t.Fatalf("referral HandleStart: %v", err)
	}
	if users.acquisitionSource != "lp_botlist_nov24" {
		t.Fatalf("referral payload overwrote the channel: %q", users.acquisitionSource)
	}

	// The buy-credits deep link is an action, not a channel.
	if err := uc.HandleStart(ctx, 508, TelegramUser{TelegramID: 508, LanguageCode: "en"}, StartPayloadBuyCredits); err != nil {
		t.Fatalf("buy credits HandleStart: %v", err)
	}
	if users.acquisitionSource != "lp_botlist_nov24" {
		t.Fatalf("buy-credits payload was recorded as a channel: %q", users.acquisitionSource)
	}
}
