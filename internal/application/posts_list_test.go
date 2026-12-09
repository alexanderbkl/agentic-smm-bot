package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// The post list used to send every draft with all of its media: 20 posts meant
// 40+ messages with full images, and the newest draft was buried at the bottom.
// It is now one text page, newest first, with a sneak peek and no media; media
// appears only when a draft is opened.

func postsListBot(t *testing.T, drafts int) (*BotUseCase, *fakeTelegramSender, *fakeClientRepository, *fakePostDraftRepository, *domain.Client, TelegramUser) {
	t.Helper()
	uc, tg, clients, postDrafts, _, _, _ := newTestBotUseCase(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 901, FirstName: "Nia", LanguageCode: "en"}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for i := 0; i < drafts; i++ {
		draft := &domain.PostDraft{
			ClientID:         client.ID,
			UserID:           user.ID,
			Caption:          fmt.Sprintf("caption number %d", i+1),
			CaptionInstagram: fmt.Sprintf("instagram caption number %d", i+1),
			Status:           domain.PostDraftStatusDraft,
			CreatedAt:        base.Add(time.Duration(i) * time.Hour),
		}
		if err := postDrafts.Create(ctx, draft); err != nil {
			t.Fatalf("create draft %d: %v", i, err)
		}
	}
	return uc, tg, clients, postDrafts, client, tgUser
}

func TestPostsListSendsTextOnlyNewestFirst(t *testing.T) {
	uc, tg, _, _, client, tgUser := postsListBot(t, 3)
	ctx := context.Background()

	if err := uc.sendClientPosts(ctx, 100, tgUser, client.ID); err != nil {
		t.Fatalf("sendClientPosts: %v", err)
	}

	if tg.photos != 0 || tg.videos != 0 {
		t.Fatalf("the list must not send media, got %d photos / %d videos", tg.photos, tg.videos)
	}
	if len(tg.messages) != 1 {
		t.Fatalf("expected a single list message, got %d", len(tg.messages))
	}
	body := tg.messages[0]
	// Newest (3) before oldest (1).
	i3 := strings.Index(body, "number 3")
	i1 := strings.Index(body, "number 1")
	if i3 < 0 || i1 < 0 {
		t.Fatalf("list missing entries: %q", body)
	}
	if i3 > i1 {
		t.Fatalf("list is not newest-first: %q", body)
	}
	if !strings.Contains(body, "page 1 of 1") || !strings.Contains(body, "3 posts") {
		t.Fatalf("header missing page info: %q", body)
	}
	// One button per post, opening it.
	if len(tg.rowsHistory) != 1 {
		t.Fatalf("expected one keyboard, got %d", len(tg.rowsHistory))
	}
	rows := tg.rowsHistory[0]
	var opens int
	for _, row := range rows {
		for _, b := range row {
			if strings.HasPrefix(b.CallbackData, cbPostOpen+":") {
				opens++
			}
		}
	}
	if opens != 3 {
		t.Fatalf("open buttons = %d, want 3 (%v)", opens, rows)
	}
}

func TestPostsListPaginates(t *testing.T) {
	uc, tg, _, _, client, tgUser := postsListBot(t, 12)
	ctx := context.Background()

	if err := uc.sendClientPosts(ctx, 100, tgUser, client.ID); err != nil {
		t.Fatalf("page 0: %v", err)
	}
	first := tg.messages[len(tg.messages)-1]
	if !strings.Contains(first, "page 1 of 3") {
		t.Fatalf("first page header: %q", first)
	}
	// Page 0 has no "newer" button, only "older".
	var hasPrev, hasNext bool
	for _, row := range tg.rowsHistory[len(tg.rowsHistory)-1] {
		for _, b := range row {
			if strings.HasPrefix(b.CallbackData, cbPostsPage+":1:0") {
				hasPrev = true
			}
			if strings.HasPrefix(b.CallbackData, cbPostsPage+":1:1") {
				hasNext = true
			}
		}
	}
	if hasPrev || !hasNext {
		t.Fatalf("first page navigation wrong (prev=%v next=%v)", hasPrev, hasNext)
	}

	if err := uc.sendClientPostsPage(ctx, 100, tgUser, client.ID, 1); err != nil {
		t.Fatalf("page 1: %v", err)
	}
	second := tg.messages[len(tg.messages)-1]
	if !strings.Contains(second, "page 2 of 3") {
		t.Fatalf("second page header: %q", second)
	}
	// Page 1 held drafts 12..8; page 2 must start at 7 and not repeat 12.
	if strings.Contains(second, "number 12") {
		t.Fatalf("page 2 repeats a page-1 entry: %q", second)
	}
	if !strings.Contains(second, "number 7") {
		t.Fatalf("page 2 does not start where page 1 ended: %q", second)
	}

	// A stale page number clamps instead of rendering an empty screen.
	if err := uc.sendClientPostsPage(ctx, 100, tgUser, client.ID, 99); err != nil {
		t.Fatalf("page 99: %v", err)
	}
	last := tg.messages[len(tg.messages)-1]
	if !strings.Contains(last, "page 3 of 3") {
		t.Fatalf("out-of-range page not clamped: %q", last)
	}
}

func TestPostsListUsesUserTimezone(t *testing.T) {
	uc, tg, _, _, client, tgUser := postsListBot(t, 1)
	ctx := context.Background()

	// 2026-12-01 09:00 UTC is 10:00 in Madrid (CET, +1).
	uc.accounts = &fixedAccounts{timezone: "Europe/Madrid"}

	if err := uc.sendClientPosts(ctx, 100, tgUser, client.ID); err != nil {
		t.Fatalf("sendClientPosts: %v", err)
	}
	if body := tg.messages[len(tg.messages)-1]; !strings.Contains(body, "10:00") {
		t.Fatalf("expected the creation time in Europe/Madrid (10:00), got %q", body)
	}
}

func TestPostsListShowsMediaCounts(t *testing.T) {
	uc, tg, _, postDrafts, client, tgUser := postsListBot(t, 1)
	ctx := context.Background()

	drafts, _ := postDrafts.ListByClientID(ctx, client.ID)
	draftID := drafts[0].ID
	img := &domain.GeneratedImage{
		ClientID: client.ID, UserID: drafts[0].UserID, PostDraftID: &draftID,
		FilePath: writeTempImageFile(t, t.TempDir()), Status: domain.ImageStatusSaved,
	}
	if err := uc.generatedImages.Create(ctx, img); err != nil {
		t.Fatalf("seed image: %v", err)
	}

	if err := uc.sendClientPosts(ctx, 100, tgUser, client.ID); err != nil {
		t.Fatalf("sendClientPosts: %v", err)
	}
	body := tg.messages[len(tg.messages)-1]
	if !strings.Contains(body, "🖼 1") {
		t.Fatalf("media count missing from the list: %q", body)
	}
}

func TestOpenPostFromListShowsMediaAndActions(t *testing.T) {
	uc, tg, _, postDrafts, client, tgUser := postsListBot(t, 1)
	ctx := context.Background()

	drafts, _ := postDrafts.ListByClientID(ctx, client.ID)
	draftID := drafts[0].ID
	img := &domain.GeneratedImage{
		ClientID: client.ID, UserID: drafts[0].UserID, PostDraftID: &draftID,
		FilePath: writeTempImageFile(t, t.TempDir()), Status: domain.ImageStatusSaved,
	}
	if err := uc.generatedImages.Create(ctx, img); err != nil {
		t.Fatalf("seed image: %v", err)
	}

	if err := uc.openPost(ctx, 100, tgUser, draftID); err != nil {
		t.Fatalf("openPost: %v", err)
	}
	if tg.photos != 1 {
		t.Fatalf("opening a draft must send its media, got %d photos", tg.photos)
	}
	last := tg.rowsHistory[len(tg.rowsHistory)-1]
	var hasPublish bool
	for _, row := range last {
		for _, b := range row {
			if strings.HasPrefix(b.CallbackData, cbPostPublish+":") {
				hasPublish = true
			}
		}
	}
	if !hasPublish {
		t.Fatalf("opened draft has no publish action: %v", last)
	}
}

func TestParsePagePayload(t *testing.T) {
	id, page, err := parsePagePayload("7:2")
	if err != nil || id != 7 || page != 2 {
		t.Fatalf("parsePagePayload = (%d,%d,%v)", id, page, err)
	}
	for _, bad := range []string{"", "7", "7:x", "x:1", "1:2:3"} {
		if _, _, err := parsePagePayload(bad); err == nil {
			t.Errorf("parsePagePayload(%q) should fail", bad)
		}
	}
}

func TestSortDraftsNewestFirstStableOnTies(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	drafts := []domain.PostDraft{
		{ID: 1, CreatedAt: at},
		{ID: 3, CreatedAt: at},
		{ID: 2, CreatedAt: at.Add(time.Hour)},
	}
	sortDraftsNewestFirst(drafts)
	if drafts[0].ID != 2 || drafts[1].ID != 3 || drafts[2].ID != 1 {
		t.Fatalf("unexpected order: %v", []int64{drafts[0].ID, drafts[1].ID, drafts[2].ID})
	}
}

// fixedAccounts is a minimal ports.AccountRepository returning one timezone.
type fixedAccounts struct {
	ports.AccountRepository
	timezone string
}

func (f *fixedAccounts) Get(context.Context, int64) (*domain.Account, error) {
	return &domain.Account{Timezone: f.timezone}, nil
}

// codedPublishError mimics a TikTok business error: the bot must explain it
// instead of replying "try again later".
type codedPublishError struct{ code string }

func (e *codedPublishError) Error() string      { return "tiktok " + e.code }
func (e *codedPublishError) TikTokCode() string { return e.code }

func TestTikTokPublishProblemExplainsBusinessErrors(t *testing.T) {
	uc, _, _, _, _, _, _ := newTestBotUseCase(t)

	msg, ok := uc.tiktokPublishProblem(i18n.English,
		&codedPublishError{code: "unaudited_client_can_only_post_to_private_accounts"})
	if !ok {
		t.Fatalf("unaudited code not explained: %q", msg)
	}
	// The user cannot fix this, so the copy must not send them to the TikTok
	// developer portal or ask for anything to be configured, and it must offer
	// the action that works today.
	for _, bad := range []string{"developer portal", "Apply", "audit"} {
		if strings.Contains(msg, bad) {
			t.Fatalf("copy still asks the user to do developer work (%q): %q", bad, msg)
		}
	}
	if !strings.Contains(msg, "download") {
		t.Fatalf("copy should tell the user they can upload it manually: %q", msg)
	}

	msg, ok = uc.tiktokPublishProblem(i18n.English, &codedPublishError{code: "scope_not_authorized"})
	if !ok || !strings.Contains(msg, "permission") {
		t.Fatalf("scope code not explained: ok=%v msg=%q", ok, msg)
	}

	if _, ok := uc.tiktokPublishProblem(i18n.English, &codedPublishError{code: "something_else"}); ok {
		t.Fatal("unknown codes must fall back to the generic message")
	}
	if _, ok := uc.tiktokPublishProblem(i18n.English, errors.New("network down")); ok {
		t.Fatal("plain errors must fall back to the generic message")
	}
}

// A draft with no media must say why it cannot be published instead of just
// showing fewer buttons than the draft above it in the list.
func TestDraftWithoutMediaExplainsMissingPublishButtons(t *testing.T) {
	uc, tg, _, postDrafts, client, _ := postsListBot(t, 1)
	ctx := context.Background()

	drafts, _ := postDrafts.ListByClientID(ctx, client.ID)
	draft := drafts[0]

	if err := uc.sendPostDraftWithMedia(ctx, 100, i18n.English, draft, false); err != nil {
		t.Fatalf("sendPostDraftWithMedia: %v", err)
	}

	body := strings.Join(tg.messages, "\n")
	if !strings.Contains(body, "Media: none yet") {
		t.Fatalf("media status missing: %q", body)
	}
	if !strings.Contains(body, "can't publish a post without an image") {
		t.Fatalf("no explanation for the missing publish buttons: %q", body)
	}
	// And it must not offer publishing.
	last := tg.rowsHistory[len(tg.rowsHistory)-1]
	for _, row := range last {
		for _, b := range row {
			if strings.HasPrefix(b.CallbackData, cbPostPublish+":") {
				t.Fatalf("publish offered for a draft with no media: %v", b)
			}
		}
	}
}

// A draft with media must show the counts and the publish/schedule actions.
func TestDraftWithMediaShowsCountsAndActions(t *testing.T) {
	uc, tg, _, postDrafts, client, _ := postsListBot(t, 1)
	ctx := context.Background()

	drafts, _ := postDrafts.ListByClientID(ctx, client.ID)
	draftID := drafts[0].ID
	img := &domain.GeneratedImage{
		ClientID: client.ID, UserID: drafts[0].UserID, PostDraftID: &draftID,
		FilePath: writeTempImageFile(t, t.TempDir()), Status: domain.ImageStatusSaved,
	}
	if err := uc.generatedImages.Create(ctx, img); err != nil {
		t.Fatalf("seed image: %v", err)
	}

	if err := uc.sendPostDraftWithMedia(ctx, 100, i18n.English, drafts[0], false); err != nil {
		t.Fatalf("sendPostDraftWithMedia: %v", err)
	}
	body := strings.Join(tg.messages, "\n")
	if !strings.Contains(body, "Media: 🖼 1") {
		t.Fatalf("media counts missing: %q", body)
	}
	if strings.Contains(body, "can't publish a post without") {
		t.Fatalf("wrong hint on a draft that has media: %q", body)
	}

	last := tg.rowsHistory[len(tg.rowsHistory)-1]
	var hasPublish, hasSchedule bool
	for _, row := range last {
		for _, b := range row {
			if strings.HasPrefix(b.CallbackData, cbPostPublish+":") {
				hasPublish = true
			}
			if strings.HasPrefix(b.CallbackData, cbPostSchedule+":") {
				hasSchedule = true
			}
		}
	}
	if !hasPublish || !hasSchedule {
		t.Fatalf("actions missing (publish=%v schedule=%v): %v", hasPublish, hasSchedule, last)
	}
}

// The list must flag drafts that cannot be published, so the empty duplicate of
// a real post is not mistaken for it.
func TestPostsListFlagsDraftsWithoutMedia(t *testing.T) {
	uc, tg, _, postDrafts, client, tgUser := postsListBot(t, 2)
	ctx := context.Background()

	drafts, _ := postDrafts.ListByClientID(ctx, client.ID)
	img := &domain.GeneratedImage{
		ClientID: client.ID, UserID: drafts[0].UserID, PostDraftID: &drafts[0].ID,
		FilePath: writeTempImageFile(t, t.TempDir()), Status: domain.ImageStatusSaved,
	}
	if err := uc.generatedImages.Create(ctx, img); err != nil {
		t.Fatalf("seed image: %v", err)
	}

	if err := uc.sendClientPosts(ctx, 100, tgUser, client.ID); err != nil {
		t.Fatalf("sendClientPosts: %v", err)
	}
	body := tg.messages[len(tg.messages)-1]
	if !strings.Contains(body, "no media") {
		t.Fatalf("draft without media not flagged: %q", body)
	}
	if !strings.Contains(body, "🖼 1") {
		t.Fatalf("draft with media not counted: %q", body)
	}
}
