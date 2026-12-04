package application

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/imagestore"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// --- fakes -----------------------------------------------------------------

type fakeTelegramSender struct {
	messages  []string
	edits     []string
	deleted   []int
	photos    int
	videos    int
	documents int
	// rowsHistory records the inline keyboard rows passed to every
	// SendMessageWithInlineKeyboard/SendPhotoWithInlineKeyboard/
	// SendVideoWithInlineKeyboard call, in call order, so tests can assert
	// which specific media message the Publish/Schedule/Delete actions
	// ended up attached to.
	rowsHistory [][][]ports.InlineButton
}

func (f *fakeTelegramSender) SendMessage(chatID int64, text string) error {
	f.messages = append(f.messages, text)
	return nil
}

func (f *fakeTelegramSender) SendMessageWithKeyboard(chatID int64, text string, buttons []string) error {
	f.messages = append(f.messages, text)
	return nil
}

func (f *fakeTelegramSender) SendMessageWithInlineKeyboard(chatID int64, text string, rows [][]ports.InlineButton) error {
	f.messages = append(f.messages, text)
	f.rowsHistory = append(f.rowsHistory, rows)
	return nil
}

func (f *fakeTelegramSender) SendPhotoWithInlineKeyboard(chatID int64, photo []byte, filename string, caption string, rows [][]ports.InlineButton) error {
	f.photos++
	f.messages = append(f.messages, caption)
	f.rowsHistory = append(f.rowsHistory, rows)
	return nil
}

func (f *fakeTelegramSender) SendDocumentWithInlineKeyboard(chatID int64, document []byte, filename string, caption string, rows [][]ports.InlineButton) error {
	f.documents++
	f.messages = append(f.messages, caption)
	f.rowsHistory = append(f.rowsHistory, rows)
	return nil
}

func (f *fakeTelegramSender) SendVideoWithInlineKeyboard(chatID int64, video []byte, filename string, caption string, rows [][]ports.InlineButton) error {
	f.videos++
	f.messages = append(f.messages, caption)
	f.rowsHistory = append(f.rowsHistory, rows)
	return nil
}

func (f *fakeTelegramSender) EditMessageWithInlineKeyboard(chatID int64, messageID int, text string, rows [][]ports.InlineButton) error {
	f.edits = append(f.edits, text)
	f.rowsHistory = append(f.rowsHistory, rows)
	return nil
}

func (f *fakeTelegramSender) DeleteMessage(chatID int64, messageID int) error {
	f.deleted = append(f.deleted, messageID)
	return nil
}

func (f *fakeTelegramSender) AnswerCallbackQuery(callbackID string, text string) error {
	return nil
}

func (f *fakeTelegramSender) SendStarsInvoice(chatID int64, title, description, payload string, stars int) error {
	f.messages = append(f.messages, fmt.Sprintf("invoice:%s:%d", payload, stars))
	return nil
}

func (f *fakeTelegramSender) AnswerPreCheckoutQuery(queryID string, ok bool, errorMessage string) error {
	return nil
}

func (f *fakeTelegramSender) DownloadFile(fileID string) ([]byte, error) {
	return []byte("fake-photo-bytes:" + fileID), nil
}

type fakeHealthRepository struct{}

func (fakeHealthRepository) Ping(ctx context.Context) error { return nil }

type fakeUserRepository struct {
	usersByTelegramID map[int64]*domain.User
	nextID            int64
	acquisitionSource string
}

func newFakeUserRepository() *fakeUserRepository {
	return &fakeUserRepository{usersByTelegramID: make(map[int64]*domain.User)}
}

func (f *fakeUserRepository) FindByTelegramID(ctx context.Context, telegramID int64) (*domain.User, error) {
	u, ok := f.usersByTelegramID[telegramID]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	return u, nil
}

func (f *fakeUserRepository) FindByID(ctx context.Context, id int64) (*domain.User, error) {
	for _, u := range f.usersByTelegramID {
		if u.ID == id {
			return u, nil
		}
	}
	return nil, domain.ErrUserNotFound
}

func (f *fakeUserRepository) Create(ctx context.Context, user *domain.User) error {
	f.nextID++
	user.ID = f.nextID
	if user.LastSeenAt.IsZero() {
		user.LastSeenAt = time.Now()
	}
	f.usersByTelegramID[user.TelegramID] = user
	return nil
}

func (f *fakeUserRepository) UpdateLastSeen(ctx context.Context, id int64) error { return nil }

func (f *fakeUserRepository) SetAcquisitionSource(ctx context.Context, id int64, source string) error {
	f.acquisitionSource = source
	return nil
}

func (f *fakeUserRepository) UpdateLanguage(ctx context.Context, id int64, language string) error {
	for _, u := range f.usersByTelegramID {
		if u.ID == id {
			u.PreferredLanguage = language
		}
	}
	return nil
}

type fakeUserMessageRepository struct{}

func (fakeUserMessageRepository) Create(ctx context.Context, message domain.UserMessage) error {
	return nil
}

type fakeClientRepository struct {
	clientsByID map[int64]*domain.Client
}

func newFakeClientRepository() *fakeClientRepository {
	return &fakeClientRepository{clientsByID: make(map[int64]*domain.Client)}
}

func (f *fakeClientRepository) Create(ctx context.Context, client *domain.Client) error {
	if client.ID == 0 {
		var maxID int64
		for id := range f.clientsByID {
			if id > maxID {
				maxID = id
			}
		}
		client.ID = maxID + 1
	}
	stored := *client
	f.clientsByID[client.ID] = &stored
	return nil
}

func (f *fakeClientRepository) FindByID(ctx context.Context, id int64) (*domain.Client, error) {
	c, ok := f.clientsByID[id]
	if !ok {
		return nil, domain.ErrClientNotFound
	}
	return c, nil
}

func (f *fakeClientRepository) ListByUserID(ctx context.Context, userID int64) ([]domain.Client, error) {
	var out []domain.Client
	for _, c := range f.clientsByID {
		if c.UserID == userID {
			out = append(out, *c)
		}
	}
	return out, nil
}

func (f *fakeClientRepository) Update(ctx context.Context, client *domain.Client) error { return nil }

func (f *fakeClientRepository) Delete(ctx context.Context, id int64) error {
	delete(f.clientsByID, id)
	return nil
}

func (f *fakeClientRepository) UpdateInstagramCredentials(ctx context.Context, id int64, accountID string, accessToken string, expiresAt *time.Time) error {
	c, ok := f.clientsByID[id]
	if !ok {
		return domain.ErrClientNotFound
	}
	c.InstagramAccountID = &accountID
	c.InstagramAccessToken = &accessToken
	c.InstagramTokenExpiresAt = expiresAt
	return nil
}

func (f *fakeClientRepository) UpdateTikTokCredentials(ctx context.Context, id int64, openID string, accessToken string, expiresAt *time.Time) error {
	c, ok := f.clientsByID[id]
	if !ok {
		return domain.ErrClientNotFound
	}
	c.TikTokOpenID = &openID
	c.TikTokAccessToken = &accessToken
	c.TikTokTokenExpiresAt = expiresAt
	return nil
}

func (f *fakeClientRepository) UpdateLinkedInCredentials(ctx context.Context, id int64, personURN string, accessToken string, expiresAt *time.Time) error {
	c, ok := f.clientsByID[id]
	if !ok {
		return domain.ErrClientNotFound
	}
	c.LinkedInPersonURN = &personURN
	c.LinkedInAccessToken = &accessToken
	c.LinkedInTokenExpiresAt = expiresAt
	return nil
}

type fakePostDraftRepository struct {
	draftsByID map[int64]*domain.PostDraft
	nextID     int64
}

func newFakePostDraftRepository() *fakePostDraftRepository {
	return &fakePostDraftRepository{draftsByID: make(map[int64]*domain.PostDraft)}
}

func (f *fakePostDraftRepository) Create(ctx context.Context, draft *domain.PostDraft) error {
	f.nextID++
	draft.ID = f.nextID
	stored := *draft
	f.draftsByID[draft.ID] = &stored
	return nil
}

func (f *fakePostDraftRepository) ListByClientID(ctx context.Context, clientID int64) ([]domain.PostDraft, error) {
	var out []domain.PostDraft
	for _, d := range f.draftsByID {
		if d.ClientID == clientID {
			out = append(out, *d)
		}
	}
	return out, nil
}

func (f *fakePostDraftRepository) FindByID(ctx context.Context, id int64) (*domain.PostDraft, error) {
	d, ok := f.draftsByID[id]
	if !ok {
		return nil, domain.ErrPostDraftNotFound
	}
	return d, nil
}

func (f *fakePostDraftRepository) Delete(ctx context.Context, id int64) error {
	if _, ok := f.draftsByID[id]; !ok {
		return domain.ErrPostDraftNotFound
	}
	delete(f.draftsByID, id)
	return nil
}

func (f *fakePostDraftRepository) UpdateStatus(ctx context.Context, id int64, status string) error {
	d, ok := f.draftsByID[id]
	if !ok {
		return domain.ErrPostDraftNotFound
	}
	d.Status = status
	return nil
}

func (f *fakePostDraftRepository) UpdateContent(ctx context.Context, id int64, caption, captionInstagram, captionTikTok, captionLinkedIn, hashtags string) error {
	d, ok := f.draftsByID[id]
	if !ok {
		return domain.ErrPostDraftNotFound
	}
	d.Caption, d.CaptionInstagram, d.CaptionTikTok, d.CaptionLinkedIn, d.Hashtags = caption, captionInstagram, captionTikTok, captionLinkedIn, hashtags
	return nil
}

func (f *fakePostDraftRepository) Schedule(ctx context.Context, id int64, scheduledAt time.Time, chatID int64, enqueue func(ctx context.Context, tx *sql.Tx) (int64, error)) error {
	d, ok := f.draftsByID[id]
	if !ok {
		return domain.ErrPostDraftNotFound
	}
	jobID, err := enqueue(ctx, nil)
	if err != nil {
		return err
	}
	d.Status = domain.PostDraftStatusScheduled
	scheduledAtCopy := scheduledAt
	d.ScheduledAt = &scheduledAtCopy
	d.ScheduledChatID = &chatID
	d.RiverJobID = &jobID
	return nil
}

// fakeJobEnqueuer is an in-memory ports.JobEnqueuer used by tests instead
// of a real River client, recording enqueued jobs for assertions.
type fakeJobEnqueuer struct {
	nextID int64
	calls  []fakeEnqueuedJob
	err    error
}

type fakeEnqueuedJob struct {
	postDraftID int64
	chatID      int64
	scheduledAt time.Time
}

func (f *fakeJobEnqueuer) EnqueuePublishPost(ctx context.Context, tx *sql.Tx, postDraftID, chatID int64, platform string, scheduledAt time.Time) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	f.nextID++
	f.calls = append(f.calls, fakeEnqueuedJob{postDraftID: postDraftID, chatID: chatID, scheduledAt: scheduledAt})
	return f.nextID, nil
}

type fakeGeneratedImageRepository struct {
	imagesByID map[int64]*domain.GeneratedImage
	nextID     int64
	deleted    []int64
}

func newFakeGeneratedImageRepository() *fakeGeneratedImageRepository {
	return &fakeGeneratedImageRepository{imagesByID: make(map[int64]*domain.GeneratedImage)}
}

func (f *fakeGeneratedImageRepository) Create(ctx context.Context, image *domain.GeneratedImage) error {
	f.nextID++
	image.ID = f.nextID
	stored := *image
	f.imagesByID[image.ID] = &stored
	return nil
}

func (f *fakeGeneratedImageRepository) FindByID(ctx context.Context, id int64) (*domain.GeneratedImage, error) {
	img, ok := f.imagesByID[id]
	if !ok {
		return nil, domain.ErrGeneratedImageNotFound
	}
	return img, nil
}

func (f *fakeGeneratedImageRepository) ListByClientID(ctx context.Context, clientID int64) ([]domain.GeneratedImage, error) {
	var out []domain.GeneratedImage
	for _, img := range f.imagesByID {
		if img.ClientID == clientID {
			out = append(out, *img)
		}
	}
	return out, nil
}

func (f *fakeGeneratedImageRepository) ListByPostDraftID(ctx context.Context, postDraftID int64) ([]domain.GeneratedImage, error) {
	var out []domain.GeneratedImage
	for _, img := range f.imagesByID {
		if img.PostDraftID != nil && *img.PostDraftID == postDraftID {
			out = append(out, *img)
		}
	}
	return out, nil
}

func (f *fakeGeneratedImageRepository) AttachToPostDraft(ctx context.Context, id int64, postDraftID int64) error {
	img, ok := f.imagesByID[id]
	if !ok {
		return domain.ErrGeneratedImageNotFound
	}
	img.PostDraftID = &postDraftID
	img.Status = domain.ImageStatusSaved
	return nil
}

func (f *fakeGeneratedImageRepository) UpdateResult(ctx context.Context, id int64, filePath string, costUSD *float64, status string) error {
	img, ok := f.imagesByID[id]
	if !ok {
		return domain.ErrGeneratedImageNotFound
	}
	img.FilePath = filePath
	img.CostUSD = costUSD
	img.Status = status
	return nil
}

func (f *fakeGeneratedImageRepository) Delete(ctx context.Context, id int64) error {
	if _, ok := f.imagesByID[id]; !ok {
		return domain.ErrGeneratedImageNotFound
	}
	delete(f.imagesByID, id)
	f.deleted = append(f.deleted, id)
	return nil
}

type fakeGeneratedVideoRepository struct {
	videosByID map[int64]*domain.GeneratedVideo
	nextID     int64
	deleted    []int64
}

func newFakeGeneratedVideoRepository() *fakeGeneratedVideoRepository {
	return &fakeGeneratedVideoRepository{videosByID: make(map[int64]*domain.GeneratedVideo)}
}

func (f *fakeGeneratedVideoRepository) Create(ctx context.Context, video *domain.GeneratedVideo) error {
	f.nextID++
	video.ID = f.nextID
	stored := *video
	f.videosByID[video.ID] = &stored
	return nil
}

func (f *fakeGeneratedVideoRepository) FindByID(ctx context.Context, id int64) (*domain.GeneratedVideo, error) {
	vid, ok := f.videosByID[id]
	if !ok {
		return nil, domain.ErrGeneratedVideoNotFound
	}
	return vid, nil
}

func (f *fakeGeneratedVideoRepository) ListByClientID(ctx context.Context, clientID int64) ([]domain.GeneratedVideo, error) {
	var out []domain.GeneratedVideo
	for _, vid := range f.videosByID {
		if vid.ClientID == clientID {
			out = append(out, *vid)
		}
	}
	return out, nil
}

func (f *fakeGeneratedVideoRepository) ListByPostDraftID(ctx context.Context, postDraftID int64) ([]domain.GeneratedVideo, error) {
	var out []domain.GeneratedVideo
	for _, vid := range f.videosByID {
		if vid.PostDraftID != nil && *vid.PostDraftID == postDraftID {
			out = append(out, *vid)
		}
	}
	return out, nil
}

func (f *fakeGeneratedVideoRepository) AttachToPostDraft(ctx context.Context, id int64, postDraftID int64) error {
	vid, ok := f.videosByID[id]
	if !ok {
		return domain.ErrGeneratedVideoNotFound
	}
	vid.PostDraftID = &postDraftID
	vid.Status = domain.VideoStatusSaved
	return nil
}

func (f *fakeGeneratedVideoRepository) UpdateResult(ctx context.Context, id int64, filePath string, costUSD *float64, status string) error {
	vid, ok := f.videosByID[id]
	if !ok {
		return domain.ErrGeneratedVideoNotFound
	}
	vid.FilePath = filePath
	vid.CostUSD = costUSD
	vid.Status = status
	return nil
}

func (f *fakeGeneratedVideoRepository) Delete(ctx context.Context, id int64) error {
	if _, ok := f.videosByID[id]; !ok {
		return domain.ErrGeneratedVideoNotFound
	}
	delete(f.videosByID, id)
	f.deleted = append(f.deleted, id)
	return nil
}

type fakeLLMProvider struct{}

func (fakeLLMProvider) GeneratePostIdeas(ctx context.Context, req ports.PostIdeasRequest) (*ports.PostIdeasResponse, error) {
	return nil, errors.New("not implemented")
}

func (fakeLLMProvider) ExplainModeration(ctx context.Context, req ports.ModerationExplanationRequest) (string, error) {
	return "test moderation explanation", nil
}

func (fakeLLMProvider) GenerateMotionPrompt(ctx context.Context, imagePrompt, postContext, imageURL string) (string, string, error) {
	return "slow pan", "blurry", nil
}

func (fakeLLMProvider) ModifyPostIdea(ctx context.Context, systemPrompt, originalText, userInstructions string) (*ports.PostVariation, error) {
	return nil, errors.New("not implemented")
}

func (fakeLLMProvider) GenerateNewsjackIdeas(ctx context.Context, systemPrompt, trendInput, language string) (*ports.PostIdeasResponse, error) {
	return nil, errors.New("not implemented")
}

func (fakeLLMProvider) CritiqueDraft(ctx context.Context, clientProfile, draftText string, draftImage []byte, language string) (*ports.DraftCritique, error) {
	return nil, errors.New("not implemented")
}

func (fakeLLMProvider) RunVideoTask(ctx context.Context, req ports.VideoTaskRequest) (*ports.VideoTaskResponse, error) {
	return nil, errors.New("not implemented")
}

type fakePublisher struct {
	mediaID string
	err     error
	calls   []ports.PublishOptions
}

func (f *fakePublisher) PublishPost(ctx context.Context, client *domain.Client, opts ports.PublishOptions) (string, error) {
	f.calls = append(f.calls, opts)
	if f.err != nil {
		return "", f.err
	}
	return f.mediaID, nil
}

type fakeObjectStorage struct {
	publicURL string
	err       error
}

func (f *fakeObjectStorage) UploadPublic(ctx context.Context, key string, data []byte, contentType string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return f.publicURL, nil
}

func (f *fakeObjectStorage) PresignGetURL(ctx context.Context, key string, ttl time.Duration) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return f.publicURL, nil
}

type fakeVideoProvider struct {
	asset *ports.GeneratedVideoAsset
	err   error
}

func (f *fakeVideoProvider) Name() string { return ports.VideoProviderWan25 }

func (f *fakeVideoProvider) GenerateVideo(ctx context.Context, req ports.VideoGenerationRequest) (*ports.GeneratedVideoAsset, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.asset != nil {
		return f.asset, nil
	}
	return &ports.GeneratedVideoAsset{Data: []byte("fake-video-bytes"), ContentType: "video/mp4", Extension: ".mp4"}, nil
}

func formatVidGenPayload(imageID int64, provider string) string {
	return fmt.Sprintf("%d:%s", imageID, provider)
}

func TestIsModerationErrorDetectsFalContentPolicyViolation(t *testing.T) {
	err := errors.New(`fal.ai returned status 422: {"detail":[{"loc":["body","prompt"],"msg":"The content could not be processed because it contained material flagged by a content checker.","type":"content_policy_violation"}]}`)
	if !isModerationError(err) {
		t.Fatalf("expected Fal content policy violation to be recognized as a moderation error: %v", err)
	}
}

// --- test setup --------------------------------------------------------------

func newTestBotUseCase(t *testing.T) (*BotUseCase, *fakeTelegramSender, *fakeClientRepository, *fakePostDraftRepository, *fakeGeneratedImageRepository, *fakeUserRepository, *fakeGeneratedVideoRepository) {
	t.Helper()
	uc, tg, clients, postDrafts, generatedImages, users, _, _, generatedVideos := newTestBotUseCaseWithPublisher(t, nil, nil)
	return uc, tg, clients, postDrafts, generatedImages, users, generatedVideos
}

func newTestBotUseCaseWithPublisher(t *testing.T, publisher ports.SocialPublisher, objectStorage ports.ObjectStorage) (*BotUseCase, *fakeTelegramSender, *fakeClientRepository, *fakePostDraftRepository, *fakeGeneratedImageRepository, *fakeUserRepository, ports.SocialPublisher, ports.ObjectStorage, *fakeGeneratedVideoRepository) {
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

	publishers := map[string]ports.SocialPublisher{}
	if publisher != nil {
		publishers[ports.PublisherInstagram] = publisher
	}

	uc := NewBotUseCase(
		tg,
		fakeHealthRepository{},
		users,
		fakeUserMessageRepository{},
		clients,
		fakeLLMProvider{},
		postDrafts,
		map[string]ports.ImageProvider{},
		"",
		generatedImages,
		store,
		map[string]ports.VideoProvider{},
		generatedVideos,
		videoStore,
		publishers,
		objectStorage,
		&fakeJobEnqueuer{},
		nil,
		"",
	)
	uc.syncAsyncMediaGeneration = true

	return uc, tg, clients, postDrafts, generatedImages, users, publisher, objectStorage, generatedVideos
}

type fakeImageProvider struct {
	editCalls []ports.ImageEditRequest
	editErr   error
}

func (f *fakeImageProvider) Name() string { return ports.ImageProviderDALLE }

func (f *fakeImageProvider) GenerateImage(ctx context.Context, req ports.ImageGenerationRequest) (*ports.GeneratedImageAsset, error) {
	return &ports.GeneratedImageAsset{Data: []byte("fake-image-bytes"), ContentType: "image/png", Extension: ".png"}, nil
}

func (f *fakeImageProvider) EditImage(ctx context.Context, req ports.ImageEditRequest) (*ports.GeneratedImageAsset, error) {
	f.editCalls = append(f.editCalls, req)
	if f.editErr != nil {
		return nil, f.editErr
	}
	return &ports.GeneratedImageAsset{Data: []byte("fake-edited-image-bytes"), ContentType: "image/png", Extension: ".png"}, nil
}

func newTestBotUseCaseWithImageProvider(t *testing.T) (*BotUseCase, *fakeTelegramSender, *fakeClientRepository, *fakeGeneratedImageRepository, *fakePostDraftRepository, *fakeUserRepository, *fakeImageProvider) {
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
		fakeLLMProvider{},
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

	return uc, tg, clients, generatedImages, postDrafts, users, provider
}

func writeTempImageFile(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "test-image.png")
	if err := os.WriteFile(path, []byte("fake-image-bytes"), 0o644); err != nil {
		t.Fatalf("write temp image file: %v", err)
	}
	return path
}

func writeTempVideoFile(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "test-video.mp4")
	if err := os.WriteFile(path, []byte("fake-video-bytes"), 0o644); err != nil {
		t.Fatalf("write temp video file: %v", err)
	}
	return path
}

// --- tests -------------------------------------------------------------------

func TestSendClientPosts_NoneYet(t *testing.T) {
	uc, tg, clients, _, _, users, _ := newTestBotUseCase(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 1}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	_ = users
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	if err := uc.sendClientPosts(ctx, 100, tgUser, client.ID); err != nil {
		t.Fatalf("sendClientPosts: %v", err)
	}

	if len(tg.messages) != 1 || tg.messages[0] == "" {
		t.Fatalf("expected a single 'none yet' message, got %v", tg.messages)
	}
}

func TestSendClientPosts_ListsDraftsAndImages(t *testing.T) {
	uc, tg, clients, postDrafts, generatedImages, _, _ := newTestBotUseCase(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 2}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Caption: "Hello", Hashtags: "#a #b", Status: "draft"}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}

	imgPath := writeTempImageFile(t, t.TempDir())
	postDraftID := draft.ID
	img := &domain.GeneratedImage{ClientID: client.ID, UserID: user.ID, PostDraftID: &postDraftID, FilePath: imgPath, Status: domain.ImageStatusSaved}
	if err := generatedImages.Create(ctx, img); err != nil {
		t.Fatalf("create image: %v", err)
	}

	if err := uc.sendClientPosts(ctx, 100, tgUser, client.ID); err != nil {
		t.Fatalf("sendClientPosts: %v", err)
	}

	if tg.photos != 1 {
		t.Fatalf("expected 1 photo sent, got %d", tg.photos)
	}
	if len(tg.messages) < 2 {
		t.Fatalf("expected at least a text message plus a photo message, got %v", tg.messages)
	}
	if len(tg.rowsHistory) == 0 || len(tg.rowsHistory[len(tg.rowsHistory)-1]) == 0 {
		t.Fatalf("expected the last media message to carry the publish/schedule/delete actions, got %v", tg.rowsHistory)
	}
}

func TestSendClientPosts_ListsDraftsAndVideos(t *testing.T) {
	uc, tg, clients, postDrafts, _, _, generatedVideos := newTestBotUseCase(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 2}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Caption: "Hello", Hashtags: "#a #b", Status: domain.PostDraftStatusDraft}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}

	vidPath := writeTempVideoFile(t, t.TempDir())
	postDraftID := draft.ID
	vid := &domain.GeneratedVideo{ClientID: client.ID, UserID: user.ID, PostDraftID: &postDraftID, FilePath: vidPath, Provider: ports.VideoProviderWan25, Status: domain.VideoStatusSaved}
	if err := generatedVideos.Create(ctx, vid); err != nil {
		t.Fatalf("create video: %v", err)
	}

	if err := uc.sendClientPosts(ctx, 100, tgUser, client.ID); err != nil {
		t.Fatalf("sendClientPosts: %v", err)
	}

	// This is the core regression this test guards against: a post draft
	// with only a video attached (no image) must still render its video
	// and still get Publish/Schedule buttons, instead of being treated as
	// if it had no media at all.
	if tg.videos != 1 {
		t.Fatalf("expected 1 video sent, got %d", tg.videos)
	}
	if tg.photos != 0 {
		t.Fatalf("expected no photos sent, got %d", tg.photos)
	}
	if len(tg.messages) < 2 {
		t.Fatalf("expected at least a text message plus a video message, got %v", tg.messages)
	}
	if len(tg.rowsHistory) == 0 || len(tg.rowsHistory[len(tg.rowsHistory)-1]) == 0 {
		t.Fatalf("expected the video message to carry the publish/schedule/delete actions, got %v", tg.rowsHistory)
	}
}

func TestSendClientPosts_ListsDraftsWithImagesAndVideos(t *testing.T) {
	uc, tg, clients, postDrafts, generatedImages, _, generatedVideos := newTestBotUseCase(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 2}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Caption: "Hello", Hashtags: "#a #b", Status: domain.PostDraftStatusDraft}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}
	postDraftID := draft.ID

	imgPath := writeTempImageFile(t, t.TempDir())
	img := &domain.GeneratedImage{ClientID: client.ID, UserID: user.ID, PostDraftID: &postDraftID, FilePath: imgPath, Status: domain.ImageStatusSaved}
	if err := generatedImages.Create(ctx, img); err != nil {
		t.Fatalf("create image: %v", err)
	}

	vidPath := writeTempVideoFile(t, t.TempDir())
	vid := &domain.GeneratedVideo{ClientID: client.ID, UserID: user.ID, PostDraftID: &postDraftID, FilePath: vidPath, Provider: ports.VideoProviderWan25, Status: domain.VideoStatusSaved}
	if err := generatedVideos.Create(ctx, vid); err != nil {
		t.Fatalf("create video: %v", err)
	}

	if err := uc.sendClientPosts(ctx, 100, tgUser, client.ID); err != nil {
		t.Fatalf("sendClientPosts: %v", err)
	}

	if tg.photos != 1 {
		t.Fatalf("expected 1 photo sent, got %d", tg.photos)
	}
	if tg.videos != 1 {
		t.Fatalf("expected 1 video sent, got %d", tg.videos)
	}
	if len(tg.rowsHistory) < 2 {
		t.Fatalf("expected at least 2 media messages to have been sent, got %d", len(tg.rowsHistory))
	}
	// Images are sent before videos, and the actions should only be
	// attached to the very last media item sent (the video).
	if len(tg.rowsHistory[len(tg.rowsHistory)-2]) != 0 {
		t.Fatalf("expected the image message to carry no actions, got %v", tg.rowsHistory[len(tg.rowsHistory)-2])
	}
	if len(tg.rowsHistory[len(tg.rowsHistory)-1]) == 0 {
		t.Fatalf("expected the last (video) message to carry the publish/schedule/delete actions, got %v", tg.rowsHistory)
	}
}

func TestRemovePostDraft_DeletesDraftAndImages(t *testing.T) {
	uc, tg, clients, postDrafts, generatedImages, _, _ := newTestBotUseCase(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 3}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Caption: "Hello", Status: "draft"}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}

	tmpDir := t.TempDir()
	imgPath := writeTempImageFile(t, tmpDir)
	postDraftID := draft.ID
	img := &domain.GeneratedImage{ClientID: client.ID, UserID: user.ID, PostDraftID: &postDraftID, FilePath: imgPath, Status: domain.ImageStatusSaved}
	if err := generatedImages.Create(ctx, img); err != nil {
		t.Fatalf("create image: %v", err)
	}

	if err := uc.removePostDraft(ctx, CallbackQuery{ChatID: 100, MessageID: 7, TelegramUser: tgUser}, draft.ID); err != nil {
		t.Fatalf("removePostDraft: %v", err)
	}

	if _, ok := postDrafts.draftsByID[draft.ID]; ok {
		t.Fatalf("expected post draft to be deleted")
	}
	if _, ok := generatedImages.imagesByID[img.ID]; ok {
		t.Fatalf("expected generated image row to be deleted")
	}
	if _, err := os.Stat(imgPath); !os.IsNotExist(err) {
		t.Fatalf("expected image file to be deleted from disk, stat err = %v", err)
	}

	if len(tg.deleted) != 1 || tg.deleted[0] != 7 {
		t.Fatalf("expected confirmation message 7 to be deleted, got %v", tg.deleted)
	}
	if len(tg.messages) != 0 {
		t.Fatalf("expected no new chat messages, got %v", tg.messages)
	}
}

func TestRemovePostDraft_DeletesDraftAndVideos(t *testing.T) {
	uc, tg, clients, postDrafts, _, _, generatedVideos := newTestBotUseCase(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 4}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Caption: "Hello", Status: "draft"}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}

	tmpDir := t.TempDir()
	vidPath := writeTempVideoFile(t, tmpDir)
	postDraftID := draft.ID
	vid := &domain.GeneratedVideo{ClientID: client.ID, UserID: user.ID, PostDraftID: &postDraftID, FilePath: vidPath, Status: domain.VideoStatusSaved}
	if err := generatedVideos.Create(ctx, vid); err != nil {
		t.Fatalf("create video: %v", err)
	}

	if err := uc.removePostDraft(ctx, CallbackQuery{ChatID: 100, MessageID: 7, TelegramUser: tgUser}, draft.ID); err != nil {
		t.Fatalf("removePostDraft: %v", err)
	}

	if _, ok := postDrafts.draftsByID[draft.ID]; ok {
		t.Fatalf("expected post draft to be deleted")
	}
	if _, ok := generatedVideos.videosByID[vid.ID]; ok {
		t.Fatalf("expected generated video row to be deleted")
	}
	if _, err := os.Stat(vidPath); !os.IsNotExist(err) {
		t.Fatalf("expected video file to be deleted from disk, stat err = %v", err)
	}

	if len(tg.deleted) != 1 || tg.deleted[0] != 7 {
		t.Fatalf("expected confirmation message 7 to be deleted, got %v", tg.deleted)
	}
}

func TestRemoveClient_CascadesPostDraftsImagesAndVideos(t *testing.T) {
	uc, tg, clients, postDrafts, generatedImages, _, generatedVideos := newTestBotUseCase(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 6}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Caption: "Hello", Status: "draft"}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}
	postDraftID := draft.ID

	tmpDir := t.TempDir()
	attachedImgPath := writeTempImageFile(t, tmpDir)
	attachedImg := &domain.GeneratedImage{ClientID: client.ID, UserID: user.ID, PostDraftID: &postDraftID, FilePath: attachedImgPath, Status: domain.ImageStatusSaved}
	if err := generatedImages.Create(ctx, attachedImg); err != nil {
		t.Fatalf("create attached image: %v", err)
	}

	attachedVidPath := writeTempVideoFile(t, tmpDir)
	attachedVid := &domain.GeneratedVideo{ClientID: client.ID, UserID: user.ID, PostDraftID: &postDraftID, FilePath: attachedVidPath, Status: domain.VideoStatusSaved}
	if err := generatedVideos.Create(ctx, attachedVid); err != nil {
		t.Fatalf("create attached video: %v", err)
	}

	// Orphan image/video: generated for the client but never attached to a
	// post draft (e.g. still "cached"), which should also be cleaned up
	// when the whole client is removed, not just when a post is removed.
	orphanImgPath := writeTempImageFile(t, tmpDir)
	orphanImg := &domain.GeneratedImage{ClientID: client.ID, UserID: user.ID, FilePath: orphanImgPath, Status: domain.ImageStatusCached}
	if err := generatedImages.Create(ctx, orphanImg); err != nil {
		t.Fatalf("create orphan image: %v", err)
	}

	orphanVidPath := writeTempVideoFile(t, tmpDir)
	orphanVid := &domain.GeneratedVideo{ClientID: client.ID, UserID: user.ID, FilePath: orphanVidPath, Status: domain.VideoStatusCached}
	if err := generatedVideos.Create(ctx, orphanVid); err != nil {
		t.Fatalf("create orphan video: %v", err)
	}

	if err := uc.removeClient(ctx, 100, tgUser, client.ID); err != nil {
		t.Fatalf("removeClient: %v", err)
	}

	if _, ok := clients.clientsByID[client.ID]; ok {
		t.Fatalf("expected client to be deleted")
	}
	if _, ok := postDrafts.draftsByID[draft.ID]; ok {
		t.Fatalf("expected post draft to be deleted")
	}
	for _, img := range []*domain.GeneratedImage{attachedImg, orphanImg} {
		if _, ok := generatedImages.imagesByID[img.ID]; ok {
			t.Fatalf("expected generated image %d row to be deleted", img.ID)
		}
	}
	for _, vid := range []*domain.GeneratedVideo{attachedVid, orphanVid} {
		if _, ok := generatedVideos.videosByID[vid.ID]; ok {
			t.Fatalf("expected generated video %d row to be deleted", vid.ID)
		}
	}
	for _, path := range []string{attachedImgPath, attachedVidPath, orphanImgPath, orphanVidPath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("expected file %s to be deleted from disk, stat err = %v", path, err)
		}
	}

	found := false
	for _, msg := range tg.messages {
		if msg != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected at least one confirmation message to be sent")
	}
}

func TestSendClientVideos_ListsVideos(t *testing.T) {
	uc, tg, clients, _, _, _, generatedVideos := newTestBotUseCase(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 5}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	vidPath := writeTempVideoFile(t, t.TempDir())
	vid := &domain.GeneratedVideo{ClientID: client.ID, UserID: user.ID, FilePath: vidPath, Provider: ports.VideoProviderWan25, Status: domain.VideoStatusCached}
	if err := generatedVideos.Create(ctx, vid); err != nil {
		t.Fatalf("create video: %v", err)
	}

	if err := uc.sendClientVideos(ctx, 100, tgUser, client.ID); err != nil {
		t.Fatalf("sendClientVideos: %v", err)
	}

	if tg.videos != 1 {
		t.Fatalf("expected 1 video sent, got %d", tg.videos)
	}
}

func TestSendClientVideos_NoneYet(t *testing.T) {
	uc, tg, clients, _, _, _, _ := newTestBotUseCase(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 6}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	if err := uc.sendClientVideos(ctx, 100, tgUser, client.ID); err != nil {
		t.Fatalf("sendClientVideos: %v", err)
	}

	if tg.videos != 0 {
		t.Fatalf("expected no videos sent, got %d", tg.videos)
	}
	if len(tg.messages) != 1 {
		t.Fatalf("expected exactly one 'none yet' message, got %v", tg.messages)
	}
}

func TestGenerateVideo_OffersTwoOptions(t *testing.T) {
	uc, tg, clients, _, generatedImages, _, _ := newTestBotUseCase(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 7}
	user, _, _ := uc.getOrCreateUser(ctx, tgUser)
	clients.clientsByID[1] = &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	img := &domain.GeneratedImage{ClientID: 1, UserID: user.ID, FilePath: writeTempImageFile(t, t.TempDir()), Status: domain.ImageStatusCached}
	if err := generatedImages.Create(ctx, img); err != nil {
		t.Fatalf("create image: %v", err)
	}
	if err := uc.generateVideo(ctx, 100, tgUser, formatVidGenPayload(img.ID, ports.VideoProviderWan25)); err != nil {
		t.Fatalf("generateVideo: %v", err)
	}
	if tg.videos != 0 {
		t.Fatalf("expected no video yet, got %d", tg.videos)
	}
	if err := uc.generateVideoCustom(ctx, 100, tgUser, formatVidGenPayload(img.ID, ports.VideoProviderWan25)); err != nil {
		t.Fatalf("generateVideoCustom: %v", err)
	}
	handled, err := uc.HandleWizardText(ctx, 100, "slow pan")
	if err != nil || !handled {
		t.Fatalf("expected wizard to handle prompt: %v %v", handled, err)
	}
}

func TestGenerateVideo_Success(t *testing.T) {
	uc, tg, clients, _, generatedImages, _, generatedVideos := newTestBotUseCase(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 7}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	imgPath := writeTempImageFile(t, t.TempDir())
	img := &domain.GeneratedImage{ClientID: client.ID, UserID: user.ID, FilePath: imgPath, Status: domain.ImageStatusCached}
	if err := generatedImages.Create(ctx, img); err != nil {
		t.Fatalf("create image: %v", err)
	}

	uc.videoProviders[ports.VideoProviderWan25] = &fakeVideoProvider{}
	uc.objectStorage = &fakeObjectStorage{publicURL: "https://example.com/image.png"}

	payload := formatVidGenPayload(img.ID, ports.VideoProviderWan25)
	if err := uc.generateVideoAuto(ctx, 100, tgUser, payload); err != nil {
		t.Fatalf("generateVideo: %v", err)
	}

	handled, err := uc.HandleWizardText(ctx, 100, "10")
	if err != nil || !handled {
		t.Fatalf("expected wizard to handle duration: %v %v", handled, err)
	}
	if tg.videos != 0 {
		t.Fatalf("expected no video before the prompts are confirmed, got %d", tg.videos)
	}
	if err := uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 100, TelegramUser: tgUser, Data: cbVidMotionKeep}); err != nil {
		t.Fatalf("keep motion prompt: %v", err)
	}
	if err := uc.HandleCallbackQuery(ctx, CallbackQuery{ChatID: 100, TelegramUser: tgUser, Data: cbVidNegKeep}); err != nil {
		t.Fatalf("keep negative prompt: %v", err)
	}
	if tg.videos != 1 {
		t.Fatalf("expected 1 video sent, got %d", tg.videos)
	}
	if len(generatedVideos.videosByID) != 1 {
		t.Fatalf("expected 1 generated video row, got %d", len(generatedVideos.videosByID))
	}
	for _, v := range generatedVideos.videosByID {
		if v.GeneratedImageID == nil || *v.GeneratedImageID != img.ID {
			t.Fatalf("expected video to link back to source image %d, got %v", img.ID, v.GeneratedImageID)
		}
		if v.Status != domain.VideoStatusCached {
			t.Fatalf("expected video status %q, got %q", domain.VideoStatusCached, v.Status)
		}
		if _, err := os.Stat(v.FilePath); err != nil {
			t.Fatalf("expected video file to exist on disk: %v", err)
		}
	}
}

func TestRemovePostDraft_NotOwnedByUser(t *testing.T) {
	uc, _, clients, postDrafts, _, _, _ := newTestBotUseCase(t)
	ctx := context.Background()
	owner := TelegramUser{TelegramID: 10}
	intruder := TelegramUser{TelegramID: 11}

	ownerUser, _, err := uc.getOrCreateUser(ctx, owner)
	if err != nil {
		t.Fatalf("get or create owner: %v", err)
	}
	if _, _, err := uc.getOrCreateUser(ctx, intruder); err != nil {
		t.Fatalf("get or create intruder: %v", err)
	}

	client := &domain.Client{ID: 1, UserID: ownerUser.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	draft := &domain.PostDraft{ClientID: client.ID, UserID: ownerUser.ID, Caption: "Hello", Status: "draft"}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}

	if err := uc.removePostDraft(ctx, CallbackQuery{ChatID: 100, TelegramUser: intruder}, draft.ID); err != nil {
		t.Fatalf("removePostDraft should not error even when not found: %v", err)
	}

	if _, ok := postDrafts.draftsByID[draft.ID]; !ok {
		t.Fatalf("expected post draft belonging to another user to remain untouched")
	}
}

func TestPublishPostDraft_Success(t *testing.T) {
	fakePub := &fakePublisher{mediaID: "ig_media_123"}
	fakeStorage := &fakeObjectStorage{publicURL: "https://cdn.example.com/post-drafts/1/img.png"}
	uc, tg, clients, postDrafts, generatedImages, _, _, _, _ := newTestBotUseCaseWithPublisher(t, fakePub, fakeStorage)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 1}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}

	accountID := "17841400000000000"
	accessToken := "test-token"
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme", InstagramAccountID: &accountID, InstagramAccessToken: &accessToken}
	clients.clientsByID[client.ID] = client

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Caption: "Hello", Hashtags: "#a #b", Status: domain.PostDraftStatusDraft}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}

	imgPath := writeTempImageFile(t, t.TempDir())
	postDraftID := draft.ID
	img := &domain.GeneratedImage{ClientID: client.ID, UserID: user.ID, PostDraftID: &postDraftID, FilePath: imgPath, Status: domain.ImageStatusSaved}
	if err := generatedImages.Create(ctx, img); err != nil {
		t.Fatalf("create image: %v", err)
	}

	if err := uc.publishPostDraft(ctx, 100, tgUser, draft.ID, ports.PublisherInstagram); err != nil {
		t.Fatalf("publishPostDraft: %v", err)
	}

	if len(fakePub.calls) != 1 {
		t.Fatalf("expected publisher to be called once, got %d", len(fakePub.calls))
	}
	if fakePub.calls[0].ImageURL != fakeStorage.publicURL {
		t.Fatalf("expected publisher to receive the uploaded public URL, got %q", fakePub.calls[0].ImageURL)
	}

	if postDrafts.draftsByID[draft.ID].Status != domain.PostDraftStatusPublished {
		t.Fatalf("expected post draft status to be updated to published, got %q", postDrafts.draftsByID[draft.ID].Status)
	}

	found := false
	for _, msg := range tg.messages {
		if msg != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a confirmation message to be sent")
	}
}

func TestPublishPostDraft_PublishesVideoAsReel(t *testing.T) {
	fakePub := &fakePublisher{mediaID: "ig_media_456"}
	fakeStorage := &fakeObjectStorage{publicURL: "https://cdn.example.com/post-drafts/1/vid.mp4"}
	uc, tg, clients, postDrafts, _, _, _, _, generatedVideos := newTestBotUseCaseWithPublisher(t, fakePub, fakeStorage)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 1}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}

	accountID := "17841400000000000"
	accessToken := "test-token"
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme", InstagramAccountID: &accountID, InstagramAccessToken: &accessToken}
	clients.clientsByID[client.ID] = client

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Caption: "Hello", Hashtags: "#a #b", Status: domain.PostDraftStatusDraft}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}

	vidPath := writeTempVideoFile(t, t.TempDir())
	postDraftID := draft.ID
	vid := &domain.GeneratedVideo{ClientID: client.ID, UserID: user.ID, PostDraftID: &postDraftID, FilePath: vidPath, Provider: ports.VideoProviderWan25, Status: domain.VideoStatusSaved}
	if err := generatedVideos.Create(ctx, vid); err != nil {
		t.Fatalf("create video: %v", err)
	}

	if err := uc.publishPostDraft(ctx, 100, tgUser, draft.ID, ports.PublisherInstagram); err != nil {
		t.Fatalf("publishPostDraft: %v", err)
	}

	if len(fakePub.calls) != 1 {
		t.Fatalf("expected publisher to be called once, got %d", len(fakePub.calls))
	}
	if fakePub.calls[0].VideoURL != fakeStorage.publicURL {
		t.Fatalf("expected publisher to receive the uploaded video public URL, got %q", fakePub.calls[0].VideoURL)
	}
	if fakePub.calls[0].ImageURL != "" {
		t.Fatalf("expected no image URL to be set when publishing a video, got %q", fakePub.calls[0].ImageURL)
	}

	if postDrafts.draftsByID[draft.ID].Status != domain.PostDraftStatusPublished {
		t.Fatalf("expected post draft status to be updated to published, got %q", postDrafts.draftsByID[draft.ID].Status)
	}

	found := false
	for _, msg := range tg.messages {
		if msg != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a confirmation message to be sent")
	}
}

func TestPublishPostDraft_PrefersVideoOverImageWhenBothAttached(t *testing.T) {
	fakePub := &fakePublisher{mediaID: "ig_media_789"}
	fakeStorage := &fakeObjectStorage{publicURL: "https://cdn.example.com/post-drafts/1/vid.mp4"}
	uc, _, clients, postDrafts, generatedImages, _, _, _, generatedVideos := newTestBotUseCaseWithPublisher(t, fakePub, fakeStorage)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 1}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}

	accountID := "17841400000000000"
	accessToken := "test-token"
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme", InstagramAccountID: &accountID, InstagramAccessToken: &accessToken}
	clients.clientsByID[client.ID] = client

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Caption: "Hello", Status: domain.PostDraftStatusDraft}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}
	postDraftID := draft.ID

	imgPath := writeTempImageFile(t, t.TempDir())
	img := &domain.GeneratedImage{ClientID: client.ID, UserID: user.ID, PostDraftID: &postDraftID, FilePath: imgPath, Status: domain.ImageStatusSaved}
	if err := generatedImages.Create(ctx, img); err != nil {
		t.Fatalf("create image: %v", err)
	}

	vidPath := writeTempVideoFile(t, t.TempDir())
	vid := &domain.GeneratedVideo{ClientID: client.ID, UserID: user.ID, PostDraftID: &postDraftID, FilePath: vidPath, Provider: ports.VideoProviderWan25, Status: domain.VideoStatusSaved}
	if err := generatedVideos.Create(ctx, vid); err != nil {
		t.Fatalf("create video: %v", err)
	}

	if err := uc.publishPostDraft(ctx, 100, tgUser, draft.ID, ports.PublisherInstagram); err != nil {
		t.Fatalf("publishPostDraft: %v", err)
	}

	if len(fakePub.calls) != 1 {
		t.Fatalf("expected publisher to be called once, got %d", len(fakePub.calls))
	}
	if fakePub.calls[0].VideoURL != fakeStorage.publicURL {
		t.Fatalf("expected the video to take precedence and be published as a Reel, got VideoURL=%q ImageURL=%q", fakePub.calls[0].VideoURL, fakePub.calls[0].ImageURL)
	}
	if fakePub.calls[0].ImageURL != "" {
		t.Fatalf("expected no image URL to be set when a video is also attached, got %q", fakePub.calls[0].ImageURL)
	}
}

func TestPublishPostDraft_MissingMedia(t *testing.T) {
	fakePub := &fakePublisher{mediaID: "ig_media_123"}
	uc, tg, clients, postDrafts, _, _, _, _, _ := newTestBotUseCaseWithPublisher(t, fakePub, nil)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 1}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}

	accountID := "17841400000000000"
	accessToken := "test-token"
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme", InstagramAccountID: &accountID, InstagramAccessToken: &accessToken}
	clients.clientsByID[client.ID] = client

	// Production always has an image provider; the add-image button in the
	// reply depends on one being configured.
	uc.imageProviders = map[string]ports.ImageProvider{ports.ImageProviderDALLE: &fakeImageProvider{}}

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Caption: "Hello", Status: domain.PostDraftStatusDraft}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}

	if err := uc.publishPostDraft(ctx, 100, tgUser, draft.ID, ports.PublisherInstagram); err != nil {
		t.Fatalf("publishPostDraft: %v", err)
	}

	if len(fakePub.calls) != 0 {
		t.Fatalf("expected publisher not to be called when the draft has no media, got %d calls", len(fakePub.calls))
	}
	if postDrafts.draftsByID[draft.ID].Status != domain.PostDraftStatusDraft {
		t.Fatalf("expected post draft status to remain draft, got %q", postDrafts.draftsByID[draft.ID].Status)
	}
	// The warning alone used to be a dead end. It must be followed by the
	// draft card, whose "add image" button is the way out.
	if len(tg.messages) < 1 || tg.messages[0] == "" {
		t.Fatalf("expected a 'missing media' message, got %v", tg.messages)
	}
	if len(tg.rowsHistory) == 0 {
		t.Fatal("no action buttons after the missing-media warning")
	}
	last := tg.rowsHistory[len(tg.rowsHistory)-1]
	var callbacks []string
	for _, row := range last {
		for _, b := range row {
			callbacks = append(callbacks, b.CallbackData)
		}
	}
	hasAddImage := false
	for _, cb := range callbacks {
		if strings.HasPrefix(cb, cbDraftImage+":") {
			hasAddImage = true
		}
	}
	if !hasAddImage {
		t.Fatalf("missing-media reply offers no way to add media: %v", callbacks)
	}
}

func TestScheduleWizard_Success(t *testing.T) {
	uc, _, clients, postDrafts, _, _, _ := newTestBotUseCase(t)
	jobEnqueuer := &fakeJobEnqueuer{}
	uc.jobs = jobEnqueuer
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 1}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}

	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Caption: "Hello", Status: domain.PostDraftStatusDraft}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}

	chatID := int64(100)
	if err := uc.startScheduleWizard(ctx, chatID, tgUser, draft.ID); err != nil {
		t.Fatalf("startScheduleWizard: %v", err)
	}
	if _, ok := uc.getScheduleWizard(chatID); !ok {
		t.Fatalf("expected an active schedule wizard for chat %d", chatID)
	}

	handled, err := uc.HandleWizardText(ctx, chatID, "2099-01-31 18:00")
	if err != nil {
		t.Fatalf("HandleWizardText: %v", err)
	}
	if !handled {
		t.Fatalf("expected the schedule wizard to handle the date/time input")
	}

	if _, ok := uc.getScheduleWizard(chatID); ok {
		t.Fatalf("expected the schedule wizard to be cleared after completion")
	}

	updated := postDrafts.draftsByID[draft.ID]
	if updated.Status != domain.PostDraftStatusScheduled {
		t.Fatalf("expected post draft status to be scheduled, got %q", updated.Status)
	}
	if updated.ScheduledAt == nil || updated.ScheduledAt.Format("2006-01-02 15:04") != "2099-01-31 18:00" {
		t.Fatalf("expected scheduled_at to be set to the parsed time, got %v", updated.ScheduledAt)
	}
	if updated.ScheduledChatID == nil || *updated.ScheduledChatID != chatID {
		t.Fatalf("expected scheduled_chat_id to be set to %d, got %v", chatID, updated.ScheduledChatID)
	}
	if updated.RiverJobID == nil {
		t.Fatalf("expected river_job_id to be set")
	}

	if len(jobEnqueuer.calls) != 1 {
		t.Fatalf("expected exactly one job to be enqueued, got %d", len(jobEnqueuer.calls))
	}
	if jobEnqueuer.calls[0].postDraftID != draft.ID {
		t.Fatalf("expected enqueued job for post draft %d, got %d", draft.ID, jobEnqueuer.calls[0].postDraftID)
	}
	if jobEnqueuer.calls[0].chatID != chatID {
		t.Fatalf("expected enqueued job for chat %d, got %d", chatID, jobEnqueuer.calls[0].chatID)
	}
}

func TestScheduleWizard_RejectsPastTime(t *testing.T) {
	uc, _, clients, postDrafts, _, _, _ := newTestBotUseCase(t)
	jobEnqueuer := &fakeJobEnqueuer{}
	uc.jobs = jobEnqueuer
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 1}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}

	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Caption: "Hello", Status: domain.PostDraftStatusDraft}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}

	chatID := int64(100)
	if err := uc.startScheduleWizard(ctx, chatID, tgUser, draft.ID); err != nil {
		t.Fatalf("startScheduleWizard: %v", err)
	}

	handled, err := uc.HandleWizardText(ctx, chatID, "2000-01-01 00:00")
	if err != nil {
		t.Fatalf("HandleWizardText: %v", err)
	}
	if !handled {
		t.Fatalf("expected the schedule wizard to handle the input")
	}

	if _, ok := uc.getScheduleWizard(chatID); !ok {
		t.Fatalf("expected the schedule wizard to remain active after a rejected past time")
	}
	if len(jobEnqueuer.calls) != 0 {
		t.Fatalf("expected no job to be enqueued for a past time, got %d", len(jobEnqueuer.calls))
	}
	if postDrafts.draftsByID[draft.ID].Status != domain.PostDraftStatusDraft {
		t.Fatalf("expected post draft status to remain draft, got %q", postDrafts.draftsByID[draft.ID].Status)
	}
}

func TestPublishPostDraft_MissingCredentials(t *testing.T) {
	fakePub := &fakePublisher{mediaID: "ig_media_123"}
	uc, _, clients, postDrafts, generatedImages, _, _, _, _ := newTestBotUseCaseWithPublisher(t, fakePub, nil)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 1}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}

	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Caption: "Hello", Status: domain.PostDraftStatusDraft}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}

	imgPath := writeTempImageFile(t, t.TempDir())
	postDraftID := draft.ID
	img := &domain.GeneratedImage{ClientID: client.ID, UserID: user.ID, PostDraftID: &postDraftID, FilePath: imgPath, Status: domain.ImageStatusSaved}
	if err := generatedImages.Create(ctx, img); err != nil {
		t.Fatalf("create image: %v", err)
	}

	if err := uc.publishPostDraft(ctx, 100, tgUser, draft.ID, ports.PublisherInstagram); err != nil {
		t.Fatalf("publishPostDraft: %v", err)
	}

	if len(fakePub.calls) != 0 {
		t.Fatalf("expected publisher not to be called without instagram credentials")
	}
	if postDrafts.draftsByID[draft.ID].Status == domain.PostDraftStatusPublished {
		t.Fatalf("expected post draft status to remain unpublished")
	}
}

func TestInstagramWizard_ConnectsCredentialsAndEnablesPublish(t *testing.T) {
	fakePub := &fakePublisher{mediaID: "ig_media_123"}
	fakeStorage := &fakeObjectStorage{publicURL: "https://cdn.example.com/post-drafts/1/img.png"}
	uc, tg, clients, postDrafts, generatedImages, _, _, _, _ := newTestBotUseCaseWithPublisher(t, fakePub, fakeStorage)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 1}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}

	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	if client.HasInstagramCredentials() {
		t.Fatalf("expected client to start without instagram credentials")
	}

	const chatID = 100
	if err := uc.startInstagramWizard(ctx, chatID, tgUser, client.ID); err != nil {
		t.Fatalf("startInstagramWizard: %v", err)
	}
	if _, ok := uc.getInstagramWizard(chatID); !ok {
		t.Fatalf("expected an in-progress instagram wizard for chat")
	}

	handled, err := uc.HandleWizardText(ctx, chatID, "17841400000000000")
	if err != nil {
		t.Fatalf("HandleWizardText (account id): %v", err)
	}
	if !handled {
		t.Fatalf("expected account id text to be handled by the instagram wizard")
	}

	handled, err = uc.HandleWizardText(ctx, chatID, "test-access-token")
	if err != nil {
		t.Fatalf("HandleWizardText (access token): %v", err)
	}
	if !handled {
		t.Fatalf("expected access token text to be handled by the instagram wizard")
	}

	if _, ok := uc.getInstagramWizard(chatID); ok {
		t.Fatalf("expected the instagram wizard to be cleared after completion")
	}

	updated := clients.clientsByID[client.ID]
	if !updated.HasInstagramCredentials() {
		t.Fatalf("expected client to have instagram credentials persisted")
	}
	if got := *updated.InstagramAccountID; got != "17841400000000000" {
		t.Fatalf("unexpected instagram account id: %q", got)
	}
	if got := *updated.InstagramAccessToken; got != "test-access-token" {
		t.Fatalf("unexpected instagram access token: %q", got)
	}

	// Now that credentials are set, publishing the post draft should
	// actually call the publisher instead of bailing out early.
	draft := &domain.PostDraft{ClientID: client.ID, UserID: user.ID, Caption: "Hello", Status: domain.PostDraftStatusDraft}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatalf("create draft: %v", err)
	}
	imgPath := writeTempImageFile(t, t.TempDir())
	postDraftID := draft.ID
	img := &domain.GeneratedImage{ClientID: client.ID, UserID: user.ID, PostDraftID: &postDraftID, FilePath: imgPath, Status: domain.ImageStatusSaved}
	if err := generatedImages.Create(ctx, img); err != nil {
		t.Fatalf("create image: %v", err)
	}

	if err := uc.publishPostDraft(ctx, chatID, tgUser, draft.ID, ports.PublisherInstagram); err != nil {
		t.Fatalf("publishPostDraft: %v", err)
	}
	if len(fakePub.calls) != 1 {
		t.Fatalf("expected publisher to be called once now that credentials are connected, got %d", len(fakePub.calls))
	}

	found := false
	for _, msg := range tg.messages {
		if msg != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a confirmation message to be sent")
	}
}

func TestImageWizard_FromExamples_CollectsPhotosThenEditsAndOffersFullFlux(t *testing.T) {
	uc, tg, clients, generatedImages, _, users, provider := newTestBotUseCaseWithImageProvider(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 1}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	_ = users
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	chatID := int64(100)
	if err := uc.startImageWizard(ctx, chatID, tgUser, client.ID, imageWizardModeFromExamples, ""); err != nil {
		t.Fatalf("startImageWizard: %v", err)
	}

	for i := 0; i < ports.MaxEditImages; i++ {
		handled, err := uc.HandleWizardPhoto(ctx, chatID, fmt.Sprintf("file-%d", i))
		if err != nil {
			t.Fatalf("HandleWizardPhoto: %v", err)
		}
		if !handled {
			t.Fatalf("expected photo %d to be handled by the active image wizard", i)
		}
	}

	handled, err := uc.HandleWizardText(ctx, chatID, "a cool composed banner")
	if err != nil {
		t.Fatalf("HandleWizardText: %v", err)
	}
	if !handled {
		t.Fatalf("expected the prompt text to be handled by the active image wizard")
	}

	if len(provider.editCalls) != 1 {
		t.Fatalf("expected EditImage to be called once, got %d", len(provider.editCalls))
	}
	if len(provider.editCalls[0].Images) != ports.MaxEditImages {
		t.Fatalf("expected %d images passed to EditImage, got %d", ports.MaxEditImages, len(provider.editCalls[0].Images))
	}
	if provider.editCalls[0].Prompt != "a cool composed banner" {
		t.Fatalf("unexpected prompt passed to EditImage: %q", provider.editCalls[0].Prompt)
	}

	images, err := generatedImages.ListByClientID(ctx, client.ID)
	if err != nil {
		t.Fatalf("list generated images: %v", err)
	}
	if len(images) != 1 {
		t.Fatalf("expected 1 generated image to be persisted, got %d", len(images))
	}
	if images[0].VariationIndex != imageVariationIndexStandalone {
		t.Fatalf("expected standalone variation index %d, got %d", imageVariationIndexStandalone, images[0].VariationIndex)
	}
	if images[0].PostDraftID != nil {
		t.Fatalf("expected image to not be attached to a post draft yet, got %v", *images[0].PostDraftID)
	}

	if tg.photos != 1 {
		t.Fatalf("expected 1 photo reply, got %d", tg.photos)
	}
	lastRows := tg.rowsHistory[len(tg.rowsHistory)-1]
	if len(lastRows) != 2 || len(lastRows[0]) != 1 {
		t.Fatalf("expected Discard + Generate Video rows for standalone image, got %#v", lastRows)
	}

	if _, ok := uc.getImageWizard(chatID); ok {
		t.Fatalf("expected the image wizard to be cleared after finishing")
	}
}

func TestImageWizard_Edit_SinglePhotoWithCaptionCompletesInOneMessage(t *testing.T) {
	uc, _, clients, generatedImages, _, users, provider := newTestBotUseCaseWithImageProvider(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 1}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	_ = users
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	chatID := int64(200)
	if err := uc.startImageWizard(ctx, chatID, tgUser, client.ID, imageWizardModeEdit, ""); err != nil {
		t.Fatalf("startImageWizard: %v", err)
	}

	// Mimics cmd/bot/main.go's handlePhotoMessage: a single photo+caption
	// message feeds the photo first, then the caption as text.
	handled, err := uc.HandleWizardPhoto(ctx, chatID, "file-1")
	if err != nil {
		t.Fatalf("HandleWizardPhoto: %v", err)
	}
	if !handled {
		t.Fatalf("expected the photo to be handled")
	}

	handled, err = uc.HandleWizardText(ctx, chatID, "make the sky purple")
	if err != nil {
		t.Fatalf("HandleWizardText: %v", err)
	}
	if !handled {
		t.Fatalf("expected the caption to be handled as the prompt")
	}

	if len(provider.editCalls) != 1 || len(provider.editCalls[0].Images) != 1 {
		t.Fatalf("expected EditImage called once with exactly 1 image, got %#v", provider.editCalls)
	}

	images, err := generatedImages.ListByClientID(ctx, client.ID)
	if err != nil {
		t.Fatalf("list generated images: %v", err)
	}
	if len(images) != 1 {
		t.Fatalf("expected 1 generated image to be persisted, got %d", len(images))
	}
}

func TestImageWizard_Cancel(t *testing.T) {
	uc, tg, clients, _, _, users, _ := newTestBotUseCaseWithImageProvider(t)
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 1}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	_ = users
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	chatID := int64(300)
	if err := uc.startImageWizard(ctx, chatID, tgUser, client.ID, imageWizardModeFromExamples, ""); err != nil {
		t.Fatalf("startImageWizard: %v", err)
	}

	handled, err := uc.HandleWizardText(ctx, chatID, "/cancel")
	if err != nil {
		t.Fatalf("HandleWizardText: %v", err)
	}
	if !handled {
		t.Fatalf("expected /cancel to be handled")
	}
	if _, ok := uc.getImageWizard(chatID); ok {
		t.Fatalf("expected the image wizard to be cleared after /cancel")
	}
	if len(tg.messages) == 0 {
		t.Fatalf("expected a cancellation confirmation message")
	}
}

func TestKeepImage_StandaloneImageCreatesDraftFromPrompt(t *testing.T) {
	uc, tg, clients, generatedImages, postDrafts, users, provider := newTestBotUseCaseWithImageProvider(t)
	_ = provider
	ctx := context.Background()
	tgUser := TelegramUser{TelegramID: 1}

	user, _, err := uc.getOrCreateUser(ctx, tgUser)
	if err != nil {
		t.Fatalf("get or create user: %v", err)
	}
	_ = users
	client := &domain.Client{ID: 1, UserID: user.ID, Name: "Acme"}
	clients.clientsByID[client.ID] = client

	imgPath := writeTempImageFile(t, t.TempDir())
	img := &domain.GeneratedImage{
		ClientID:       client.ID,
		UserID:         user.ID,
		VariationIndex: imageVariationIndexStandalone,
		Provider:       ports.ImageProviderDALLE,
		Prompt:         "a standalone edited image",
		FilePath:       imgPath,
		Status:         domain.ImageStatusCached,
	}
	if err := generatedImages.Create(ctx, img); err != nil {
		t.Fatalf("create generated image: %v", err)
	}

	if err := uc.keepImage(ctx, 400, tgUser, fmt.Sprintf("%d", img.ID)); err != nil {
		t.Fatalf("keepImage: %v", err)
	}

	drafts, err := postDrafts.ListByClientID(ctx, client.ID)
	if err != nil {
		t.Fatalf("list post drafts: %v", err)
	}
	if len(drafts) != 1 {
		t.Fatalf("expected 1 post draft to be created, got %d", len(drafts))
	}
	if drafts[0].Caption != "a standalone edited image" {
		t.Fatalf("expected draft caption to be the image prompt, got %q", drafts[0].Caption)
	}

	kept, err := generatedImages.FindByID(ctx, img.ID)
	if err != nil {
		t.Fatalf("find generated image: %v", err)
	}
	if kept.Status != domain.ImageStatusSaved || kept.PostDraftID == nil || *kept.PostDraftID != drafts[0].ID {
		t.Fatalf("expected image to be attached to the new draft, got status=%q postDraftID=%v", kept.Status, kept.PostDraftID)
	}

	_ = tg
}

func TestFormatImageModelName(t *testing.T) {
	cases := map[string]string{
		"gpt-image-2": "GPT Image 2",
		"gpt-image-1": "GPT Image 1",
		"dall-e-3":    "DALL-E 3",
		"":            "",
	}
	for in, want := range cases {
		if got := FormatImageModelName(in); got != want {
			t.Errorf("FormatImageModelName(%q) = %q, want %q", in, got, want)
		}
	}
}
