package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// scriptedCreativeLLM returns deterministic ideas/critiques and records
// the inputs it received.
type scriptedCreativeLLM struct {
	fakeLLMProvider
	mu            sync.Mutex
	ideaCalls     []ports.PostIdeasRequest
	newsjackCalls []string
	critiques     []critiqueCall
	failIdeas     bool
}

type critiqueCall struct {
	profile, text, lang string
	image               []byte
}

func (s *scriptedCreativeLLM) ideas(prefix string) *ports.PostIdeasResponse {
	cost := 0.003
	resp := &ports.PostIdeasResponse{CostUSD: &cost}
	for i := range resp.Variations {
		resp.Variations[i] = ports.PostVariation{
			Caption:          fmt.Sprintf("%s caption %d", prefix, i),
			CaptionInstagram: fmt.Sprintf("%s ig %d #tag", prefix, i),
			CaptionTikTok:    fmt.Sprintf("%s tt %d", prefix, i),
			Hashtags:         []string{"#a"},
			ImagePrompt:      fmt.Sprintf("%s image %d", prefix, i),
		}
	}
	return resp
}

func (s *scriptedCreativeLLM) GeneratePostIdeas(_ context.Context, req ports.PostIdeasRequest) (*ports.PostIdeasResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ideaCalls = append(s.ideaCalls, req)
	if s.failIdeas {
		return nil, errors.New("boom")
	}
	return s.ideas(fmt.Sprintf("batch%d", len(s.ideaCalls))), nil
}

func (s *scriptedCreativeLLM) GenerateNewsjackIdeas(_ context.Context, systemPrompt, trendInput, language string) (*ports.PostIdeasResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.newsjackCalls = append(s.newsjackCalls, trendInput)
	return s.ideas("trend"), nil
}

func (s *scriptedCreativeLLM) CritiqueDraft(_ context.Context, profile, text string, image []byte, lang string) (*ports.DraftCritique, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.critiques = append(s.critiques, critiqueCall{profile: profile, text: text, image: image, lang: lang})
	return &ports.DraftCritique{Text: "Would not stop scrolling. 4/10."}, nil
}

func (s *scriptedCreativeLLM) RunVideoTask(_ context.Context, _ ports.VideoTaskRequest) (*ports.VideoTaskResponse, error) {
	return nil, errors.New("not implemented")
}

type fakePreviewer struct{ urls []string }

func (f *fakePreviewer) Preview(_ context.Context, rawURL string) (*ports.LinkPreview, error) {
	f.urls = append(f.urls, rawURL)
	return &ports.LinkPreview{Title: "Big Trend", Description: "Everyone talks about it", SiteName: "News"}, nil
}

func setupCreativeBot(t *testing.T) (*BotUseCase, *fakeTelegramSender, *fakePostDraftRepository, *fakeGeneratedImageRepository, *scriptedCreativeLLM, TelegramUser, *domain.Client) {
	t.Helper()
	uc, tg, clients, generatedImages, postDrafts, users, _ := newTestBotUseCaseWithImageProvider(t)
	llm := &scriptedCreativeLLM{}
	uc.llm = llm
	tgUser := TelegramUser{TelegramID: 555, FirstName: "Ana", LanguageCode: "en"}
	user := &domain.User{TelegramID: tgUser.TelegramID, FirstName: "Ana", PreferredLanguage: "en"}
	if err := users.Create(context.Background(), user); err != nil {
		t.Fatal(err)
	}
	client := &domain.Client{ID: 7, UserID: user.ID, Name: "Bakery", Material: "Sourdough for busy parents", Goals: "More orders", Platform: "instagram", Language: "es"}
	clients.clientsByID[client.ID] = client
	return uc, tg, postDrafts, generatedImages, llm, tgUser, client
}

func lastMessage(tg *fakeTelegramSender) string {
	if len(tg.messages) == 0 {
		return ""
	}
	return tg.messages[len(tg.messages)-1]
}

func TestClientMenuShowsCreativeButtons(t *testing.T) {
	uc, tg, _, _, _, tgUser, client := setupCreativeBot(t)
	if err := uc.sendClientMenu(context.Background(), 1, tgUser, client.ID); err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, row := range tg.rowsHistory[len(tg.rowsHistory)-1] {
		for _, b := range row {
			for _, prefix := range []string{cbClientNewsjack, cbClientRoast, cbClientBulkMonth} {
				if b.CallbackData == fmt.Sprintf("%s:%d", prefix, client.ID) {
					found = append(found, prefix)
				}
			}
		}
	}
	if len(found) != 3 {
		t.Fatalf("expected 3 creative buttons, got %v", found)
	}
}

func TestNewsjackFlowGeneratesAndRegenerates(t *testing.T) {
	ctx := context.Background()
	uc, tg, postDrafts, _, llm, tgUser, client := setupCreativeBot(t)
	previewer := &fakePreviewer{}
	uc.SetLinkPreviewer(previewer)

	if err := uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 1, TelegramUser: tgUser, Data: fmt.Sprintf("%s:%d", cbClientNewsjack, client.ID)}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lastMessage(tg), "trending URL") {
		t.Fatalf("unexpected prompt: %q", lastMessage(tg))
	}
	handled, err := uc.HandleWizardText(ctx, 1, "Look at this https://news.example.com/trend.")
	if err != nil || !handled {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if len(llm.newsjackCalls) != 1 || !strings.Contains(llm.newsjackCalls[0], "Title: Big Trend") {
		t.Fatalf("trend not enriched: %v", llm.newsjackCalls)
	}
	if len(previewer.urls) != 1 || previewer.urls[0] != "https://news.example.com/trend" {
		t.Fatalf("unexpected preview urls: %v", previewer.urls)
	}
	cache, ok := uc.getGeneratedPostIdeas(1)
	if !ok || cache.trendInput == "" || cache.variations[0].CaptionTikTok != "trend tt 0" {
		t.Fatalf("unexpected cache: %+v", cache)
	}

	// Regenerate re-runs the newsjack prompt, not plain post ideas.
	if err := uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 1, TelegramUser: tgUser, Data: fmt.Sprintf("%s:%d", cbPostRegen, client.ID)}); err != nil {
		t.Fatal(err)
	}
	if len(llm.newsjackCalls) != 2 || len(llm.ideaCalls) != 0 {
		t.Fatalf("regen used wrong method: newsjack=%d ideas=%d", len(llm.newsjackCalls), len(llm.ideaCalls))
	}

	// Saving stores both platform captions.
	if err := uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 1, TelegramUser: tgUser, Data: fmt.Sprintf("%s:0:%d", cbPostSave, client.ID)}); err != nil {
		t.Fatal(err)
	}
	if len(postDrafts.draftsByID) != 1 || postDrafts.draftsByID[1].CaptionInstagram != "trend ig 0 #tag" {
		t.Fatalf("draft not saved with platform captions: %+v", postDrafts.draftsByID)
	}

	// The wizard is consumed: further text is not captured.
	if handled, _ := uc.handleCreativeWizardText(ctx, 1, "more"); handled {
		t.Fatal("newsjack wizard should be cleared")
	}
}

func TestNewsjackCancel(t *testing.T) {
	ctx := context.Background()
	uc, tg, _, _, llm, tgUser, client := setupCreativeBot(t)
	_ = uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 1, TelegramUser: tgUser, Data: fmt.Sprintf("%s:%d", cbClientNewsjack, client.ID)})
	if handled, err := uc.HandleWizardText(ctx, 1, "/cancel"); err != nil || !handled {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if len(llm.newsjackCalls) != 0 || !strings.Contains(lastMessage(tg), "ancel") {
		t.Fatalf("expected cancellation, got %q", lastMessage(tg))
	}
}

func TestRoastTextAndPhoto(t *testing.T) {
	ctx := context.Background()
	uc, tg, _, _, llm, tgUser, client := setupCreativeBot(t)

	_ = uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 1, TelegramUser: tgUser, Data: fmt.Sprintf("%s:%d", cbClientRoast, client.ID)})
	if handled, err := uc.HandleWizardText(ctx, 1, "Buy our bread now!!!"); err != nil || !handled {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if len(llm.critiques) != 1 || llm.critiques[0].text != "Buy our bread now!!!" || llm.critiques[0].image != nil {
		t.Fatalf("unexpected critique call: %+v", llm.critiques)
	}
	if !strings.Contains(llm.critiques[0].profile, "Sourdough for busy parents") || strings.Contains(llm.critiques[0].profile, "JSON") {
		t.Fatalf("profile should describe the client without the JSON contract: %q", llm.critiques[0].profile)
	}
	if llm.critiques[0].lang != "en" {
		t.Fatalf("critique should use the UI language, got %q", llm.critiques[0].lang)
	}
	if !strings.Contains(lastMessage(tg), "4/10") {
		t.Fatalf("critique not sent: %q", lastMessage(tg))
	}

	// Photo with caption.
	if handled, _ := uc.HandleRoastPhoto(ctx, 1, "file-1", "caption"); handled {
		t.Fatal("photo must not be captured without an active roast")
	}
	_ = uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 1, TelegramUser: tgUser, Data: fmt.Sprintf("%s:%d", cbClientRoast, client.ID)})
	handled, err := uc.HandleRoastPhoto(ctx, 1, "file-1", "My caption")
	if err != nil || !handled {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if len(llm.critiques) != 2 || string(llm.critiques[1].image) != "fake-photo-bytes:file-1" || llm.critiques[1].text != "My caption" {
		t.Fatalf("unexpected photo critique: %+v", llm.critiques[1])
	}
}

func TestRoastRequiresCredit(t *testing.T) {
	ctx := context.Background()
	uc, tg, _, _, llm, tgUser, client := setupCreativeBot(t)
	uc.SetAccounts(fakeAccounts{balance: 0}, nil)
	_ = uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 1, TelegramUser: tgUser, Data: fmt.Sprintf("%s:%d", cbClientRoast, client.ID)})
	if _, err := uc.HandleWizardText(ctx, 1, "draft"); err != nil {
		t.Fatal(err)
	}
	if len(llm.critiques) != 0 {
		t.Fatal("critique must not run without credit")
	}
	if !strings.Contains(strings.ToLower(lastMessage(tg)), "credit") {
		t.Fatalf("expected insufficient credit message, got %q", lastMessage(tg))
	}
}

func TestBulkMonthTelegramFlow(t *testing.T) {
	ctx := context.Background()
	uc, tg, postDrafts, generatedImages, llm, tgUser, client := setupCreativeBot(t)
	jobs := &fakeJobEnqueuer{}
	uc.jobs = jobs
	uc.bulk().concurrency = 1

	if err := uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 1, TelegramUser: tgUser, Data: fmt.Sprintf("%s:%d", cbClientBulkMonth, client.ID)}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lastMessage(tg), "Choose the content type") {
		t.Fatalf("unexpected format prompt: %q", lastMessage(tg))
	}
	if err := uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 1, TelegramUser: tgUser, Data: fmt.Sprintf("%s:%d:%s", cbBulkMedia, client.ID, BulkMediaImage)}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lastMessage(tg), "One-Click Month") {
		t.Fatalf("unexpected prompt: %q", lastMessage(tg))
	}
	if err := uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 1, TelegramUser: tgUser, Data: fmt.Sprintf("%s:%d", cbBulkSkip, client.ID)}); err != nil {
		t.Fatal(err)
	}

	foundStarted := false
	for _, m := range tg.messages {
		if strings.Contains(m, "Planning your month in the background") {
			foundStarted = true
		}
	}
	if !foundStarted {
		t.Fatalf("missing background acknowledgement: %v", tg.messages)
	}
	if want := bulkPlanBatches(BulkPlanDefaultPosts); len(llm.ideaCalls) != want {
		t.Fatalf("expected %d LLM batches, got %d", want, len(llm.ideaCalls))
	}
	if len(postDrafts.draftsByID) != BulkPlanDefaultPosts {
		t.Fatalf("expected %d drafts, got %d", BulkPlanDefaultPosts, len(postDrafts.draftsByID))
	}
	if len(jobs.calls) != BulkPlanDefaultPosts {
		t.Fatalf("expected %d scheduled jobs, got %d", BulkPlanDefaultPosts, len(jobs.calls))
	}
	for i := 1; i < len(jobs.calls); i++ {
		gap := jobs.calls[i].scheduledAt.Sub(jobs.calls[i-1].scheduledAt)
		if gap < 47*time.Hour || gap > 73*time.Hour {
			t.Fatalf("gap %d = %v, want 48-72h", i, gap)
		}
	}
	attached := 0
	for _, img := range generatedImages.imagesByID {
		if img.PostDraftID != nil && img.Status == domain.ImageStatusSaved {
			attached++
		}
	}
	if attached != BulkPlanDefaultPosts {
		t.Fatalf("expected %d attached images, got %d", BulkPlanDefaultPosts, attached)
	}
	if !strings.Contains(lastMessage(tg), "12 posts created, 12 scheduled") {
		t.Fatalf("unexpected summary: %q", lastMessage(tg))
	}
}

func TestBulkMonthReportsLLMFailure(t *testing.T) {
	ctx := context.Background()
	uc, tg, postDrafts, _, llm, tgUser, client := setupCreativeBot(t)
	llm.failIdeas = true
	_ = uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 1, TelegramUser: tgUser, Data: fmt.Sprintf("%s:%d:%s", cbBulkMedia, client.ID, BulkMediaImage)})
	if handled, err := uc.HandleWizardText(ctx, 1, "Autumn recipes"); err != nil || !handled {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if len(postDrafts.draftsByID) != 0 || !strings.Contains(lastMessage(tg), "Could not plan your month") {
		t.Fatalf("expected failure summary, got %q", lastMessage(tg))
	}
	if !strings.Contains(llm.ideaCalls[0].UserTopic, "Autumn recipes") {
		t.Fatalf("theme not passed to LLM: %q", llm.ideaCalls[0].UserTopic)
	}
}

func TestBulkPlanScheduleSpacing(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Skip("tzdata unavailable")
	}
	now := time.Date(2026, 10, 20, 22, 30, 0, 0, time.UTC) // 00:30 on the 21st in Madrid
	calls := 0
	times := bulkPlanSchedule(now, loc, 12, func(int) int { calls++; return calls % 2 })
	if len(times) != 12 {
		t.Fatalf("got %d times", len(times))
	}
	first := times[0].In(loc)
	if first.Day() != 22 || first.Hour() != bulkPlanPostHour {
		t.Fatalf("first slot = %v, want 22nd at %d:00 local", first, bulkPlanPostHour)
	}
	for i := 1; i < len(times); i++ {
		local := times[i].In(loc)
		if local.Hour() != bulkPlanPostHour {
			t.Fatalf("slot %d at %v: hour must stay stable across DST", i, local)
		}
		days := local.Sub(times[i-1].In(loc)).Hours() / 24
		if days < 1.9 || days > 3.1 {
			t.Fatalf("slot %d spacing = %.2f days", i, days)
		}
	}
}

func TestNormalizeBulkCount(t *testing.T) {
	if n, err := normalizeBulkCount(0); err != nil || n != BulkPlanDefaultPosts {
		t.Fatalf("default: %d %v", n, err)
	}
	for _, bad := range []int{9, 16, -1} {
		if _, err := normalizeBulkCount(bad); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("%d: expected ErrInvalidInput", bad)
		}
	}
}

func TestWebBulkPlanOwnershipAndCredit(t *testing.T) {
	ctx := context.Background()
	llm := &scriptedCreativeLLM{}
	clients := newFakeClientRepository()
	clients.clientsByID[3] = &domain.Client{ID: 3, UserID: 1, Name: "Shop", Language: "en"}
	postDrafts := newFakePostDraftRepository()
	w := NewWebUseCase(newFakeUserRepository(), clients, llm, postDrafts, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	w.bulk().concurrency = 1
	done := make(chan struct{})
	w.bulk().spawn = func(fn func()) { fn(); close(done) }

	if _, err := w.StartBulkPlan(ctx, 2, BulkPlanInput{ClientID: 3}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden for another user's client, got %v", err)
	}
	if _, err := w.StartBulkPlan(ctx, 1, BulkPlanInput{ClientID: 3, Count: 30}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid count, got %v", err)
	}
	w.SetAccounts(fakeAccounts{balance: 0.0001}, nil)
	if _, err := w.StartBulkPlan(ctx, 1, BulkPlanInput{ClientID: 3}); !errors.Is(err, domain.ErrInsufficientCredit) {
		t.Fatalf("expected insufficient credit, got %v", err)
	}
	w.SetAccounts(fakeAccounts{balance: 100}, nil)
	job, err := w.StartBulkPlan(ctx, 1, BulkPlanInput{ClientID: 3, Count: 10, Theme: "Launch"})
	if err != nil {
		t.Fatal(err)
	}
	<-done
	got, err := w.GetBulkPlan(ctx, 1, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != BulkPlanStatusCompleted || got.Completed != 10 || len(got.Items) != 10 {
		t.Fatalf("unexpected job: %+v", got)
	}
	// No job queue and no chat: drafts are created but left unscheduled.
	if got.Items[0].ScheduledAt != nil || len(postDrafts.draftsByID) != 10 {
		t.Fatalf("unexpected scheduling: %+v", got.Items[0])
	}
	if _, err := w.GetBulkPlan(ctx, 2, job.ID); !errors.Is(err, ErrBulkPlanNotFound) {
		t.Fatalf("other users must not see the job, got %v", err)
	}
}

func TestWebRoastAndNewsjackValidation(t *testing.T) {
	ctx := context.Background()
	llm := &scriptedCreativeLLM{}
	clients := newFakeClientRepository()
	clients.clientsByID[3] = &domain.Client{ID: 3, UserID: 1, Name: "Shop", Language: "es", Material: "Shoes"}
	w := NewWebUseCase(newFakeUserRepository(), clients, llm, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)

	if _, _, err := w.RoastDraft(ctx, 1, 3, " ", nil, "", ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid input, got %v", err)
	}
	if _, _, err := w.RoastDraft(ctx, 1, 3, "", make([]byte, maxDraftImageBytes+1), "", ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected oversize rejection, got %v", err)
	}
	c, _, err := w.RoastDraft(ctx, 1, 3, "text", []byte("img"), "", "")
	if err != nil || c.Text == "" || llm.critiques[0].lang != "es" {
		t.Fatalf("roast: %v %+v", err, llm.critiques)
	}
	if _, err := w.GenerateNewsjackIdeas(ctx, 1, 3, "", "en", ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid input, got %v", err)
	}
	v, err := w.GenerateNewsjackIdeas(ctx, 1, 3, "AI everywhere", "en", "")
	if err != nil || v[0].CaptionInstagram == "" || v[0].CostUSD == nil {
		t.Fatalf("newsjack: %v %+v", err, v)
	}
	if _, err := w.GenerateNewsjackIdeas(ctx, 2, 3, "x", "en", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
}

type recordingAccounts struct {
	fakeAccounts
	timezone string
}

func (r *recordingAccounts) Get(ctx context.Context, id int64) (*domain.Account, error) {
	a, _ := r.fakeAccounts.Get(ctx, id)
	a.Timezone = r.timezone
	return a, nil
}

func (r *recordingAccounts) SetTimezone(_ context.Context, _ int64, tz string) error {
	r.timezone = tz
	return nil
}

func TestWebUpdateSettings(t *testing.T) {
	ctx := context.Background()
	users := newFakeUserRepository()
	user := &domain.User{TelegramID: 9, PreferredLanguage: "en"}
	_ = users.Create(ctx, user)
	w := NewWebUseCase(users, newFakeClientRepository(), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	accounts := &recordingAccounts{}
	w.SetAccounts(accounts, nil)

	p, err := w.GetProfile(ctx, user.ID)
	if err != nil || p.Timezone != "UTC" || p.PreferredLanguage != "en" {
		t.Fatalf("defaults: %v %+v", err, p)
	}
	tz, lang := "Europe/Berlin", "DE"
	p, err = w.UpdateSettings(ctx, user.ID, &tz, &lang)
	if err != nil || p.Timezone != "Europe/Berlin" || p.PreferredLanguage != "de" {
		t.Fatalf("update: %v %+v", err, p)
	}
	bad := "Mars/Olympus"
	if _, err := w.UpdateSettings(ctx, user.ID, &bad, nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid timezone, got %v", err)
	}
	badLang := "fr"
	if _, err := w.UpdateSettings(ctx, user.ID, nil, &badLang); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid language, got %v", err)
	}
	tzs, langs := w.SettingsOptions()
	if len(tzs) == 0 || len(langs) != 4 {
		t.Fatalf("options: %d timezones, %d languages", len(tzs), len(langs))
	}
}
