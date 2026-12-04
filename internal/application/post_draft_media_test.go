package application

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// The bug these pin: a user generates an image (and a video) for a variation,
// never presses "Keep", then saves the variation. Publishing used to answer
// "add an image or video" because the draft was created empty, and saving the
// variation twice produced a second, empty draft next to the one holding the
// video.

// writeTempFile materialises a fake media file so sendPostDraftWithMedia can
// read it back (it skips media whose file is missing).
func writeTempFile(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("fake-media"), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

func mediaTestBot(t *testing.T) (*BotUseCase, *fakeTelegramSender, *fakeClientRepository, *fakePostDraftRepository, *fakeGeneratedImageRepository, *fakeGeneratedVideoRepository, *domain.User, *domain.Client) {
	t.Helper()
	uc, tg, clients, postDrafts, images, _, _, _, videos := newTestBotUseCaseWithPublisher(t, nil, nil)
	tgUser := TelegramUser{TelegramID: 811, FirstName: "Nia", LanguageCode: "en"}
	user, client := seedBrand(t, uc, clients, tgUser)

	uc.setGeneratedPostIdeas(811, &generatedPostIdeasState{
		userID:      user.ID,
		clientID:    client.ID,
		lang:        i18n.English,
		contentLang: "en",
		llm:         ports.LLMProviderOpenAI,
		variations: [3]ports.PostVariation{
			{Caption: "first caption", Hashtags: []string{"#one"}, ImagePrompt: "image one"},
			{Caption: "second caption", Hashtags: []string{"#two"}, ImagePrompt: "image two"},
			{Caption: "third caption", Hashtags: []string{"#three"}, ImagePrompt: "image three"},
		},
	})
	return uc, tg, clients, postDrafts, images, videos, user, client
}

// Saving a variation whose image was already generated must attach that image,
// so the draft can be published.
func TestSaveDraftAttachesAlreadyGeneratedImage(t *testing.T) {
	uc, tg, _, postDrafts, images, _, user, client := mediaTestBot(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 811, FirstName: "Nia", LanguageCode: "en"}

	img := &domain.GeneratedImage{
		ClientID: client.ID, UserID: user.ID, VariationIndex: 1,
		Provider: "dalle", Prompt: "image two", FilePath: writeTempFile(t, "two.png"),
		Status: domain.ImageStatusCached,
	}
	if err := images.Create(ctx, img); err != nil {
		t.Fatalf("seed image: %v", err)
	}

	if err := uc.savePostDraft(ctx, 811, tgUser, "1:1"); err != nil {
		t.Fatalf("savePostDraft: %v", err)
	}

	drafts, _ := postDrafts.ListByClientID(ctx, client.ID)
	if len(drafts) != 1 {
		t.Fatalf("drafts = %d, want 1", len(drafts))
	}
	attached, _ := images.ListByPostDraftID(ctx, drafts[0].ID)
	if len(attached) != 1 || attached[0].ID != img.ID {
		t.Fatalf("image not attached to the draft: %+v", attached)
	}

	// The user must be told the draft is ready, not asked to add media again.
	joined := strings.Join(tg.messages, "\n")
	if strings.Contains(joined, "Add an image") {
		t.Fatalf("stale 'add an image' message: %q", joined)
	}
	// And the draft must offer publishing, not the "add image" button.
	last := tg.rowsHistory[len(tg.rowsHistory)-1]
	var callbacks []string
	for _, row := range last {
		for _, b := range row {
			callbacks = append(callbacks, b.CallbackData)
		}
	}
	hasPublish := false
	for _, cb := range callbacks {
		if strings.HasPrefix(cb, cbPostPublish+":") {
			hasPublish = true
		}
	}
	if !hasPublish {
		t.Fatalf("no publish action after saving a draft with media: %v", callbacks)
	}
}

// Saving the same variation twice must not create a second draft.
func TestSaveDraftTwiceReusesTheDraft(t *testing.T) {
	uc, _, _, postDrafts, images, videos, user, client := mediaTestBot(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 811, FirstName: "Nia", LanguageCode: "en"}

	img := &domain.GeneratedImage{
		ClientID: client.ID, UserID: user.ID, VariationIndex: 2,
		Provider: "dalle", Prompt: "image three", FilePath: writeTempFile(t, "three.png"),
		Status: domain.ImageStatusCached,
	}
	if err := images.Create(ctx, img); err != nil {
		t.Fatalf("seed image: %v", err)
	}
	vid := &domain.GeneratedVideo{
		ClientID: client.ID, UserID: user.ID, VariationIndex: 2,
		Provider: "wan25", Prompt: "slow pan", FilePath: writeTempFile(t, "three.mp4"),
		Status: domain.VideoStatusCached,
	}
	if err := videos.Create(ctx, vid); err != nil {
		t.Fatalf("seed video: %v", err)
	}

	for i := 0; i < 2; i++ {
		if err := uc.savePostDraft(ctx, 811, tgUser, "2:1"); err != nil {
			t.Fatalf("savePostDraft #%d: %v", i+1, err)
		}
	}

	drafts, _ := postDrafts.ListByClientID(ctx, client.ID)
	if len(drafts) != 1 {
		t.Fatalf("drafts = %d, want exactly one (the second save must reuse it)", len(drafts))
	}
	attachedImages, _ := images.ListByPostDraftID(ctx, drafts[0].ID)
	attachedVideos, _ := videos.ListByPostDraftID(ctx, drafts[0].ID)
	if len(attachedImages) != 1 || len(attachedVideos) != 1 {
		t.Fatalf("draft media = %d images / %d videos, want 1/1", len(attachedImages), len(attachedVideos))
	}
}

// Keeping a video used to answer "video kept" and stop there. It must end on
// the draft with publish actions instead.
func TestKeepVideoShowsPublishActions(t *testing.T) {
	uc, tg, clients, postDrafts, _, videos, user, client := mediaTestBot(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 811, FirstName: "Nia", LanguageCode: "en"}
	_ = clients

	vid := &domain.GeneratedVideo{
		ClientID: client.ID, UserID: user.ID, VariationIndex: 0,
		Provider: "wan25", Prompt: "slow pan", FilePath: writeTempFile(t, "one.mp4"),
		Status: domain.VideoStatusCached,
	}
	if err := videos.Create(ctx, vid); err != nil {
		t.Fatalf("seed video: %v", err)
	}

	if err := uc.keepVideo(ctx, 811, tgUser, "1"); err != nil {
		t.Fatalf("keepVideo: %v", err)
	}

	drafts, _ := postDrafts.ListByClientID(ctx, client.ID)
	if len(drafts) != 1 {
		t.Fatalf("drafts = %d, want 1", len(drafts))
	}
	attached, _ := videos.ListByPostDraftID(ctx, drafts[0].ID)
	if len(attached) != 1 {
		t.Fatalf("video not attached: %+v", attached)
	}

	last := tg.rowsHistory[len(tg.rowsHistory)-1]
	var callbacks []string
	for _, row := range last {
		for _, b := range row {
			callbacks = append(callbacks, b.CallbackData)
		}
	}
	hasPublish := false
	for _, cb := range callbacks {
		if strings.HasPrefix(cb, cbPostPublish+":") {
			hasPublish = true
		}
	}
	if !hasPublish {
		t.Fatalf("keeping a video left no publish action: %v", callbacks)
	}
}

// A draft saved while its variation had media must not be reported as needing
// media.
func TestDraftHasMediaDetectsVideos(t *testing.T) {
	uc, _, _, postDrafts, _, videos, user, client := mediaTestBot(t)
	ctx := context.Background()

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Variation: 0, Caption: "x", Status: "draft"}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}
	if uc.draftHasMedia(ctx, draft.ID) {
		t.Fatal("empty draft reported as having media")
	}
	vid := &domain.GeneratedVideo{
		ClientID: client.ID, UserID: user.ID, PostDraftID: &draft.ID, VariationIndex: 0,
		Provider: "wan25", Prompt: "p", FilePath: writeTempFile(t, "v.mp4"), Status: domain.VideoStatusSaved,
	}
	if err := videos.Create(ctx, vid); err != nil {
		t.Fatalf("seed video: %v", err)
	}
	if !uc.draftHasMedia(ctx, draft.ID) {
		t.Fatal("draft with a video reported as having no media")
	}
}

// The draft card must end with a text message carrying the actions: buttons
// attached only to the last media message disappear when that send fails (a
// real photo send returned 'inline_keyboard must be of type Array' and left the
// user with a draft they could not publish).
func TestDraftCardPutsActionsOnTheTextMessage(t *testing.T) {
	uc, tg, _, postDrafts, images, videos, user, client := mediaTestBot(t)
	ctx := context.Background()

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Variation: 0, Caption: "hello", Status: "draft"}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}
	for i, name := range []string{"a.png", "b.png"} {
		img := &domain.GeneratedImage{
			ClientID: client.ID, UserID: user.ID, PostDraftID: &draft.ID, VariationIndex: 0,
			Provider: "dalle", Prompt: "p", FilePath: writeTempFile(t, name), Status: domain.ImageStatusSaved,
		}
		if err := images.Create(ctx, img); err != nil {
			t.Fatalf("seed image %d: %v", i, err)
		}
	}
	vid := &domain.GeneratedVideo{
		ClientID: client.ID, UserID: user.ID, PostDraftID: &draft.ID, VariationIndex: 0,
		Provider: "wan25", Prompt: "p", FilePath: writeTempFile(t, "v.mp4"), Status: domain.VideoStatusSaved,
	}
	if err := videos.Create(ctx, vid); err != nil {
		t.Fatalf("seed video: %v", err)
	}

	if err := uc.sendPostDraftWithMedia(ctx, 811, i18n.English, *draft, false); err != nil {
		t.Fatalf("sendPostDraftWithMedia: %v", err)
	}

	// Media messages carry no keyboard; the final text message carries them all.
	if len(tg.rowsHistory) == 0 {
		t.Fatal("no message carried a keyboard")
	}
	last := tg.rowsHistory[len(tg.rowsHistory)-1]
	var callbacks []string
	for _, row := range last {
		for _, b := range row {
			callbacks = append(callbacks, b.CallbackData)
		}
	}
	hasPublish := false
	for _, cb := range callbacks {
		if strings.HasPrefix(cb, cbPostPublish+":") {
			hasPublish = true
		}
	}
	if !hasPublish {
		t.Fatalf("draft card without a publish action: %v", callbacks)
	}
	if tg.photos != 2 || tg.videos != 1 {
		t.Fatalf("media sent = %d photos / %d videos, want 2/1", tg.photos, tg.videos)
	}
}
