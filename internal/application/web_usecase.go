package application

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"database/sql"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/imagestore"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// ErrForbidden is returned by WebUseCase methods when the authenticated
// user does not own the resource they're trying to access (e.g. a client
// or post draft belonging to a different Telegram user), so the HTTP
// handler can map it to a 403 instead of leaking a 404/500.
var ErrForbidden = errors.New("forbidden")

// WebUseCase implements the same business rules as BotUseCase (client
// management, LLM content generation, image/video generation, publishing)
// but as a stateless driving adapter for internal/adapters/httpapi instead
// of Telegram's chat-based wizards: every method takes the authenticated
// user's ID plus a plain request payload and returns a plain result,
// leaving all HTTP/JSON concerns to the httpapi package.
type WebUseCase struct {
	users      ports.UserRepository
	clients    ports.ClientRepository
	llm        ports.LLMProvider
	postDrafts ports.PostDraftRepository

	imageProviders  map[string]ports.ImageProvider
	generatedImages ports.GeneratedImageRepository
	imageStore      *imagestore.Store

	videoProviders  map[string]ports.VideoProvider
	generatedVideos ports.GeneratedVideoRepository
	videoStore      *imagestore.Store

	publishers    map[string]ports.SocialPublisher
	objectStorage ports.ObjectStorage
	jobs          ports.JobEnqueuer

	loginTokens     ports.LoginTokenRepository
	contentSessions ports.ContentSessionRepository
	usage           ports.UsageRepository
	accounts        ports.AccountRepository
	adminIDs        map[int64]bool

	llms        map[string]ports.LLMProvider
	pricing     ports.PricingRepository
	referrals   ports.ReferralRepository
	withdrawals ports.WithdrawalRepository
	botUsername string

	tiktokLinker    TikTokWebAuthLinker
	linkedinLinker  LinkedInWebAuthLinker
	contactEmail    string
	contactTelegram string

	webCreativeState

	// aiConsole is optional: nil hides the console from the web UI.
	aiConsole *AIConsole
}

func NewWebUseCase(
	users ports.UserRepository,
	clients ports.ClientRepository,
	llm ports.LLMProvider,
	postDrafts ports.PostDraftRepository,
	imageProviders map[string]ports.ImageProvider,
	generatedImages ports.GeneratedImageRepository,
	imageStore *imagestore.Store,
	videoProviders map[string]ports.VideoProvider,
	generatedVideos ports.GeneratedVideoRepository,
	videoStore *imagestore.Store,
	publishers map[string]ports.SocialPublisher,
	objectStorage ports.ObjectStorage,
	jobs ports.JobEnqueuer,
	loginTokens ports.LoginTokenRepository,
) *WebUseCase {
	return &WebUseCase{
		users:           users,
		clients:         clients,
		llm:             llm,
		postDrafts:      postDrafts,
		imageProviders:  imageProviders,
		generatedImages: generatedImages,
		imageStore:      imageStore,
		videoProviders:  videoProviders,
		generatedVideos: generatedVideos,
		videoStore:      videoStore,
		publishers:      publishers,
		objectStorage:   objectStorage,
		jobs:            jobs,
		loginTokens:     loginTokens,
	}
}

// GenerateOpaqueToken returns a URL-safe random token suitable for a
// one-time Web UI login link (see domain.LoginToken), shared by
// BotUseCase.HandleWebLoginButton (which creates the token) and this
// package's login exchange flow (which redeems it).
func GenerateOpaqueToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// ExchangeLoginToken redeems a one-time Web UI login token minted by
// BotUseCase.HandleWebLoginButton, returning the Telegram user it belongs
// to. The token is marked used atomically with the validity check so it
// cannot be replayed.
func (w *WebUseCase) ExchangeLoginToken(ctx context.Context, tokenStr string) (*domain.User, error) {
	tokenStr = strings.TrimSpace(tokenStr)
	if tokenStr == "" {
		return nil, fmt.Errorf("%w: token is required", ErrForbidden)
	}

	token, err := w.loginTokens.FindByToken(ctx, tokenStr)
	if err != nil {
		return nil, err
	}
	if !token.IsValid(time.Now()) {
		if token.UsedAt != nil {
			return nil, domain.ErrLoginTokenUsed
		}
		return nil, domain.ErrLoginTokenExpired
	}

	if err := w.loginTokens.MarkUsed(ctx, token.ID); err != nil {
		return nil, fmt.Errorf("mark login token used: %w", err)
	}

	user, err := w.users.FindByID(ctx, token.UserID)
	if err != nil {
		return nil, err
	}
	return user, nil
}

// FindUserByTelegramID returns the registered user with the given Telegram
// ID, or domain.ErrUserNotFound. Used by Telegram Login Widget sign-in.
func (w *WebUseCase) FindUserByTelegramID(ctx context.Context, telegramID int64) (*domain.User, error) {
	return w.users.FindByTelegramID(ctx, telegramID)
}

// --- Clients ---------------------------------------------------------

// ClientInput carries the client onboarding wizard fields (Name →
// Material → Goals → Platform → Language) submitted via the web UI's
// multi-step modal.
type ClientInput struct {
	Name     string
	Material string
	Goals    string
	Platform string
	Language string
}

func (w *WebUseCase) ListClients(ctx context.Context, userID int64) ([]domain.Client, error) {
	return w.clients.ListByUserID(ctx, userID)
}

func (w *WebUseCase) CreateClient(ctx context.Context, userID int64, in ClientInput) (*domain.Client, error) {
	client := &domain.Client{
		UserID:   userID,
		Name:     strings.TrimSpace(in.Name),
		Material: strings.TrimSpace(in.Material),
		Goals:    strings.TrimSpace(in.Goals),
		Platform: strings.TrimSpace(in.Platform),
		Language: strings.TrimSpace(in.Language),
		Status:   domain.ClientStatusActive,
	}
	if err := w.clients.Create(ctx, client); err != nil {
		return nil, fmt.Errorf("create client: %w", err)
	}
	return client, nil
}

func (w *WebUseCase) GetClient(ctx context.Context, userID, clientID int64) (*domain.Client, error) {
	return w.loadOwnedClient(ctx, userID, clientID)
}

func (w *WebUseCase) UpdateClient(ctx context.Context, userID, clientID int64, in ClientInput) (*domain.Client, error) {
	client, err := w.loadOwnedClient(ctx, userID, clientID)
	if err != nil {
		return nil, err
	}

	if v := strings.TrimSpace(in.Name); v != "" {
		client.Name = v
	}
	if v := strings.TrimSpace(in.Material); v != "" {
		client.Material = v
	}
	if v := strings.TrimSpace(in.Goals); v != "" {
		client.Goals = v
	}
	if v := strings.TrimSpace(in.Platform); v != "" {
		client.Platform = v
	}
	if v := strings.TrimSpace(in.Language); v != "" {
		client.Language = v
	}

	if err := w.clients.Update(ctx, client); err != nil {
		return nil, fmt.Errorf("update client: %w", err)
	}
	return client, nil
}

func (w *WebUseCase) DeleteClient(ctx context.Context, userID, clientID int64) error {
	if _, err := w.loadOwnedClient(ctx, userID, clientID); err != nil {
		return err
	}
	return w.clients.Delete(ctx, clientID)
}

// loadOwnedClient fetches clientID and verifies it belongs to userID,
// returning ErrForbidden if it belongs to someone else (rather than
// leaking whether the client ID exists at all to other users).
func (w *WebUseCase) loadOwnedClient(ctx context.Context, userID, clientID int64) (*domain.Client, error) {
	client, err := w.clients.FindByID(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if client.UserID != userID {
		return nil, ErrForbidden
	}
	return client, nil
}

// --- LLM content engine ------------------------------------------------

// GeneratePostIdeas mirrors the "Create Post" wizard: it calls the
// configured ports.LLMProvider with clientID's system prompt plus topic,
// returning the 3 caption/hashtags/image-prompt variations rendered as
// distinct AI message blocks by the web UI.
func (w *WebUseCase) GeneratePostIdeas(ctx context.Context, userID, clientID int64, topic string, lang string, model string) ([3]ports.PostVariation, error) {
	v, _, err := w.GeneratePostIdeasSession(ctx, userID, clientID, topic, lang, model)
	return v, err
}

// GeneratePostIdeasSession is GeneratePostIdeas that also persists the
// generation as a content session and returns its ID (0 when persistence
// is unavailable or failed; the generated content is still returned).
func (w *WebUseCase) GeneratePostIdeasSession(ctx context.Context, userID, clientID int64, topic string, lang string, model string) ([3]ports.PostVariation, int64, error) {
	var zero [3]ports.PostVariation
	client, err := w.loadOwnedClient(ctx, userID, clientID)
	if err != nil {
		return zero, 0, err
	}

	imagePromptLang := lang
	if v := strings.TrimSpace(client.Language); v != "" {
		lang = v
	}
	llm, llmName, err := w.resolveLLM(model)
	if err != nil {
		return zero, 0, err
	}
	if err := requireCredit(ctx, w.accounts, userID, w.textCostEstimate(ctx, llmName)); err != nil {
		return zero, 0, err
	}
	ideas, err := llm.GeneratePostIdeas(ctx, ports.PostIdeasRequest{
		ClientSystemPrompt: buildClientSystemPrompt(*client),
		UserTopic:          strings.TrimSpace(topic),
		Lang:               lang,
		ImagePromptLang:    imagePromptLang,
	})
	if err != nil {
		return zero, 0, fmt.Errorf("generate post ideas: %w", err)
	}
	recordTextUsage(ctx, w.usage, userID, llmName, ideas.CostUSD)
	// The generation cost covers all three variations; split it evenly so
	// each saved draft carries its share in post_drafts.cost_usd.
	if ideas.CostUSD != nil {
		share := *ideas.CostUSD / float64(len(ideas.Variations))
		for i := range ideas.Variations {
			c := share
			ideas.Variations[i].CostUSD = &c
		}
	}
	sessionID := w.saveContentSession(ctx, domain.ContentSessionKindPostIdeas, userID, *client, strings.TrimSpace(topic), lang, buildClientSystemPrompt(*client), ideas.Variations)
	return ideas.Variations, sessionID, nil
}

// ModifyPostIdea mirrors the bot's post_modify callback: it applies the
// free-text instructions to a single previously generated variation. The
// system prompt is always rebuilt server-side from the owned client.
func (w *WebUseCase) ModifyPostIdea(ctx context.Context, userID, clientID int64, originalText, instructions, model string) (*ports.PostVariation, error) {
	return w.ModifyPostIdeaInSession(ctx, userID, clientID, 0, 0, originalText, instructions, model)
}

// ModifyPostIdeaInSession is ModifyPostIdea that, when sessionID is
// non-zero, also replaces variation variationIndex of that content session
// with the modified one.
func (w *WebUseCase) ModifyPostIdeaInSession(ctx context.Context, userID, clientID, sessionID int64, variationIndex int, originalText, instructions, model string) (*ports.PostVariation, error) {
	client, err := w.loadOwnedClient(ctx, userID, clientID)
	if err != nil {
		return nil, err
	}
	var session *domain.ContentSession
	if sessionID != 0 {
		if session, err = w.loadOwnedContentSession(ctx, userID, clientID, sessionID); err != nil {
			return nil, err
		}
		if variationIndex < 0 || variationIndex >= len(session.Variations) {
			return nil, fmt.Errorf("%w: variation_index out of range", ErrInvalidInput)
		}
	}
	llm, llmName, err := w.resolveLLM(model)
	if err != nil {
		return nil, err
	}
	if err := requireCredit(ctx, w.accounts, userID, w.textCostEstimate(ctx, llmName)); err != nil {
		return nil, err
	}
	updated, err := llm.ModifyPostIdea(ctx, buildClientSystemPrompt(*client), originalText, strings.TrimSpace(instructions))
	if err != nil {
		return nil, fmt.Errorf("modify post idea: %w", err)
	}
	recordTextUsage(ctx, w.usage, userID, llmName, updated.CostUSD)
	if session != nil {
		variations := append([]domain.ContentSessionVariation(nil), session.Variations...)
		previous := variations[variationIndex]
		variations[variationIndex] = toSessionVariation(*updated)
		if err := w.contentSessions.UpdateVariations(ctx, session.ID, strings.TrimSpace(instructions), variations); err != nil {
			log.Printf("web: update content session %d: %v", session.ID, err)
		} else {
			w.appendSessionAlternate(ctx, session, previous)
		}
	}
	return updated, nil
}

// --- Post drafts ---------------------------------------------------------

func (w *WebUseCase) SaveDraft(ctx context.Context, userID, clientID int64, variationIndex int, variation ports.PostVariation) (*domain.PostDraft, error) {
	if _, err := w.loadOwnedClient(ctx, userID, clientID); err != nil {
		return nil, err
	}

	draft := &domain.PostDraft{
		ClientID:    clientID,
		UserID:      userID,
		Variation:   variationIndex,
		Caption:     variation.Caption,
		Hashtags:    strings.Join(variation.Hashtags, " "),
		ImagePrompt: variation.ImagePrompt,
		Status:      domain.PostDraftStatusDraft,
		CostUSD:     variation.CostUSD,

		CaptionInstagram: strings.TrimSpace(variation.CaptionInstagram),
		CaptionTikTok:    strings.TrimSpace(variation.CaptionTikTok),
		CaptionLinkedIn:  strings.TrimSpace(variation.CaptionLinkedIn),
	}
	if err := w.postDrafts.Create(ctx, draft); err != nil {
		return nil, fmt.Errorf("create draft: %w", err)
	}
	return draft, nil
}

func (w *WebUseCase) ListDrafts(ctx context.Context, userID, clientID int64) ([]domain.PostDraft, error) {
	if _, err := w.loadOwnedClient(ctx, userID, clientID); err != nil {
		return nil, err
	}
	return w.postDrafts.ListByClientID(ctx, clientID)
}

// PostWithMedia is a post draft together with the images and videos
// attached to it, mirroring the Telegram bot's per-post media listing.
type PostWithMedia struct {
	Draft  domain.PostDraft
	Images []domain.GeneratedImage
	Videos []domain.GeneratedVideo
}

// ListPostsWithMedia returns the client's post drafts, each with its
// attached images and videos.
func (w *WebUseCase) ListPostsWithMedia(ctx context.Context, userID, clientID int64) ([]PostWithMedia, error) {
	drafts, err := w.ListDrafts(ctx, userID, clientID)
	if err != nil {
		return nil, err
	}
	out := make([]PostWithMedia, 0, len(drafts))
	for _, d := range drafts {
		images, err := w.generatedImages.ListByPostDraftID(ctx, d.ID)
		if err != nil {
			return nil, fmt.Errorf("list images for post draft: %w", err)
		}
		videos, err := w.generatedVideos.ListByPostDraftID(ctx, d.ID)
		if err != nil {
			return nil, fmt.Errorf("list videos for post draft: %w", err)
		}
		out = append(out, PostWithMedia{Draft: d, Images: images, Videos: videos})
	}
	return out, nil
}

func (w *WebUseCase) loadOwnedDraft(ctx context.Context, userID, draftID int64) (*domain.PostDraft, error) {
	draft, err := w.postDrafts.FindByID(ctx, draftID)
	if err != nil {
		return nil, err
	}
	if draft.UserID != userID {
		return nil, ErrForbidden
	}
	return draft, nil
}

func (w *WebUseCase) GetDraft(ctx context.Context, userID, draftID int64) (*domain.PostDraft, error) {
	return w.loadOwnedDraft(ctx, userID, draftID)
}

func (w *WebUseCase) DeleteDraft(ctx context.Context, userID, draftID int64) error {
	if _, err := w.loadOwnedDraft(ctx, userID, draftID); err != nil {
		return err
	}
	if err := w.deleteDraftAssets(ctx, draftID); err != nil {
		return err
	}
	return w.postDrafts.Delete(ctx, draftID)
}

// ErrPublishMissingMedia is returned by PublishDraft when the draft has no
// attached image/video to publish, or (for TikTok specifically) no video.
var ErrPublishMissingMedia = errors.New("post draft has no media to publish")

// ErrPublishNotConfigured is returned by PublishDraft when platform isn't
// configured (no ports.SocialPublisher wired) or the client is missing
// credentials for it.
var ErrPublishNotConfigured = errors.New("publishing not configured for this platform/client")

// ErrPostAlreadyPublished is returned by PublishDraft/ScheduleDraft when
// the post draft has already been published.
var ErrPostAlreadyPublished = errors.New("post draft already published")

// publishTarget is everything PublishDraft needs once checkPublishable has
// verified a draft can be published to a platform.
// platformScheduled is a checkPublishable sentinel for scheduled jobs.
const platformScheduled = "\x00scheduled"

type publishTarget struct {
	draft     *domain.PostDraft
	client    *domain.Client
	platform  string
	publisher ports.SocialPublisher
	videos    []domain.GeneratedVideo
	images    []domain.GeneratedImage
}

// checkPublishable validates that draftID (owned by userID) can be
// published to platform right now: not already published, the client has
// credentials and a publisher is wired for the platform, and suitable
// media is attached. Shared by PublishDraft and ScheduleDraft so a
// scheduled post fails fast instead of at job time.
//
// platformScheduled mirrors jobs.PublishPostWorker for jobs enqueued
// without a platform: Instagram, unless the client is only connected to
// TikTok, and any attached media is accepted.
func (w *WebUseCase) checkPublishable(ctx context.Context, userID, draftID int64, platform string) (*publishTarget, error) {
	draft, err := w.loadOwnedDraft(ctx, userID, draftID)
	if err != nil {
		return nil, err
	}
	if draft.Status == domain.PostDraftStatusPublished {
		return nil, ErrPostAlreadyPublished
	}

	client, err := w.clients.FindByID(ctx, draft.ClientID)
	if err != nil {
		return nil, err
	}

	scheduled := platform == platformScheduled
	if scheduled {
		platform = ports.PublisherInstagram
		switch {
		case client.HasInstagramCredentials():
		case client.HasTikTokCredentials():
			platform = ports.PublisherTikTok
		case client.HasLinkedInCredentials():
			platform = ports.PublisherLinkedIn
		}
	}

	switch platform {
	case ports.PublisherTikTok:
		if !client.HasTikTokCredentials() {
			return nil, ErrPublishNotConfigured
		}
	case ports.PublisherLinkedIn:
		if !client.HasLinkedInCredentials() {
			return nil, ErrPublishNotConfigured
		}
	default:
		platform = ports.PublisherInstagram
		if !client.HasInstagramCredentials() {
			return nil, ErrPublishNotConfigured
		}
	}

	publisher := w.publishers[platform]
	if publisher == nil {
		return nil, ErrPublishNotConfigured
	}

	videos, err := w.generatedVideos.ListByPostDraftID(ctx, draft.ID)
	if err != nil {
		return nil, fmt.Errorf("list videos for post draft: %w", err)
	}
	images, err := w.generatedImages.ListByPostDraftID(ctx, draft.ID)
	if err != nil {
		return nil, fmt.Errorf("list images for post draft: %w", err)
	}
	// LinkedIn is the only platform that can publish a text-only post.
	if len(videos) == 0 && len(images) == 0 && platform != ports.PublisherLinkedIn {
		return nil, ErrPublishMissingMedia
	}
	if platform == ports.PublisherTikTok && len(videos) == 0 && !scheduled {
		return nil, ErrPublishMissingMedia
	}

	return &publishTarget{draft: draft, client: client, platform: platform, publisher: publisher, videos: videos, images: images}, nil
}

// PublishDraft publishes a saved post draft to Instagram, TikTok or LinkedIn,
// mirroring BotUseCase.publishPostDraft: it resolves a publicly reachable
// media URL (via ports.ObjectStorage), calls the platform's
// ports.SocialPublisher, and marks the draft published.
func (w *WebUseCase) PublishDraft(ctx context.Context, userID, draftID int64, platform string) (publishedMediaID string, private bool, err error) {
	target, err := w.checkPublishable(ctx, userID, draftID, platform)
	if err != nil {
		return "", false, err
	}
	draft, client, platform, publisher := target.draft, target.client, target.platform, target.publisher
	videos, images := target.videos, target.images

	opts := ports.PublishOptions{}
	if len(videos) > 0 {
		videoURL, err := w.resolvePublicVideoURL(ctx, videos[0])
		if err != nil {
			return "", false, fmt.Errorf("resolve public video url: %w", err)
		}
		opts.VideoURL = videoURL
	} else if len(images) > 0 {
		imageURL, err := w.resolvePublicImageURL(ctx, images[0])
		if err != nil {
			return "", false, fmt.Errorf("resolve public image url: %w", err)
		}
		opts.ImageURL = imageURL
	}

	// Omni-Channel Splitter: use the platform-specific caption variant,
	// falling back to the generic caption for older drafts.
	opts.Caption = draft.CaptionFor(platform)

	mediaID, err := publisher.PublishPost(ctx, client, opts)
	// A restricted-visibility publish succeeded; report it so the web UI can
	// say the post is private instead of claiming a public post that the
	// author's followers cannot see.
	var privateVis *ports.PrivateVisibilityError
	if err != nil && !errors.As(err, &privateVis) {
		return "", false, fmt.Errorf("publish post to %s: %w", platform, err)
	}

	if err := w.postDrafts.UpdateStatus(ctx, draft.ID, domain.PostDraftStatusPublished); err != nil {
		return "", false, fmt.Errorf("update post draft status: %w", err)
	}
	return mediaID, privateVis != nil, nil
}

// ScheduleDraft queues a saved post draft for later publishing via the
// background job queue, notifying chatID (the user's Telegram private
// chat, whose ID equals their Telegram user ID) once the job runs.
//
// Scheduled posts publish to Instagram, or to TikTok for TikTok-only
// clients (see jobs.PublishPostWorker); the same pre-flight checks fail
// with ErrPublishNotConfigured/ErrPublishMissingMedia up front.
func (w *WebUseCase) ScheduleDraft(ctx context.Context, userID, draftID int64, scheduledAt time.Time, chatID int64) error {
	if _, err := w.loadOwnedDraft(ctx, userID, draftID); err != nil {
		return err
	}
	if scheduledAt.IsZero() || !scheduledAt.After(time.Now().UTC()) {
		return fmt.Errorf("%w: scheduled_at must be in the future", ErrInvalidInput)
	}
	if w.jobs == nil {
		return fmt.Errorf("%w: scheduling is not available (no job queue configured)", ErrPublishNotConfigured)
	}
	if _, err := w.checkPublishable(ctx, userID, draftID, platformScheduled); err != nil {
		return err
	}

	return w.postDrafts.Schedule(ctx, draftID, scheduledAt, chatID, func(ctx context.Context, tx *sql.Tx) (int64, error) {
		return w.jobs.EnqueuePublishPost(ctx, tx, draftID, chatID, "", scheduledAt)
	})
}

// --- Images --------------------------------------------------------------

// defaultImageProvider picks ports.ImageProviderDALLE if configured,
// otherwise any single configured provider (deterministically, by name),
// mirroring the web UI's single generic "🎨 Generate Image" action (unlike
// Telegram, which offers one button per configured provider).
func defaultImageProvider(providers map[string]ports.ImageProvider) ports.ImageProvider {
	if p, ok := providers[ports.ImageProviderDALLE]; ok {
		return p
	}
	names := make([]string, 0, len(providers))
	for name := range providers {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil
	}
	return providers[names[0]]
}

// GenerateImage creates a domain.GeneratedImage row in
// domain.ImageStatusGenerating up front and kicks off the actual
// ports.ImageProvider call on a background goroutine, so the HTTP handler
// can return immediately with the row's ID for the client to poll via
// GetImage, mirroring how fal.ai's Wan 2.5 video generation is polled
// below (image generation is normally fast, but the same async contract
// keeps the web API's media endpoints consistent).
func (w *WebUseCase) GenerateImage(ctx context.Context, userID, clientID int64, prompt string, variationIndex int, lang string, model string, standalone bool) (*domain.GeneratedImage, error) {
	if _, err := w.loadOwnedClient(ctx, userID, clientID); err != nil {
		return nil, err
	}
	if standalone {
		if strings.TrimSpace(prompt) == "" {
			return nil, fmt.Errorf("%w: prompt is required", ErrInvalidInput)
		}
		// Mirrors the bot's standalone image wizard: detached from any post
		// draft, marked saved once generation succeeds.
		variationIndex = imageVariationIndexStandalone
	}
	provider := defaultImageProvider(w.imageProviders)
	if name := strings.ToLower(strings.TrimSpace(model)); name != "" {
		p, ok := w.imageProviders[name]
		if !ok || p == nil {
			return nil, fmt.Errorf("%w: unknown image model %q", ErrInvalidInput, name)
		}
		provider = p
	}
	if provider == nil {
		return nil, fmt.Errorf("no image provider configured")
	}

	imageEstimate := domain.ApplyMarkup(estimateImageCostUSD(provider.Name()), w.markups(ctx)[markupKey(domain.UsageKindImage, provider.Name())])
	if err := requireCredit(ctx, w.accounts, userID, imageEstimate); err != nil {
		return nil, err
	}

	record := &domain.GeneratedImage{
		ClientID:       clientID,
		UserID:         userID,
		VariationIndex: variationIndex,
		Provider:       provider.Name(),
		Prompt:         prompt,
		Status:         domain.ImageStatusGenerating,
	}
	if err := w.generatedImages.Create(ctx, record); err != nil {
		return nil, fmt.Errorf("create generated image: %w", err)
	}

	finalStatus := domain.ImageStatusCached
	if standalone {
		finalStatus = domain.ImageStatusSaved
	}
	go w.generateImageAsync(context.WithoutCancel(ctx), record.ID, provider, prompt, lang, finalStatus)

	return record, nil
}

func (w *WebUseCase) generateImageAsync(ctx context.Context, imageID int64, provider ports.ImageProvider, prompt, lang, finalStatus string) {
	asset, err := provider.GenerateImage(ctx, ports.ImageGenerationRequest{Prompt: prompt, Lang: lang})
	if err != nil {
		log.Printf("generate image %d (%s): %v", imageID, provider.Name(), err)
		_ = w.generatedImages.UpdateResult(ctx, imageID, "", nil, domain.ImageStatusFailed)
		return
	}

	absPath, err := w.imageStore.Save(asset.Data, asset.Extension)
	if err != nil {
		log.Printf("generate image %d: save file: %v", imageID, err)
		_ = w.generatedImages.UpdateResult(ctx, imageID, "", nil, domain.ImageStatusFailed)
		return
	}

	_ = w.generatedImages.UpdateResult(ctx, imageID, absPath, asset.CostUSD, finalStatus)
}

func (w *WebUseCase) ListImages(ctx context.Context, userID, clientID int64) ([]domain.GeneratedImage, error) {
	if _, err := w.loadOwnedClient(ctx, userID, clientID); err != nil {
		return nil, err
	}
	return w.generatedImages.ListByClientID(ctx, clientID)
}

func (w *WebUseCase) loadOwnedImage(ctx context.Context, userID, imageID int64) (*domain.GeneratedImage, error) {
	img, err := w.generatedImages.FindByID(ctx, imageID)
	if err != nil {
		return nil, err
	}
	if img.UserID != userID {
		return nil, ErrForbidden
	}
	return img, nil
}

func (w *WebUseCase) GetImage(ctx context.Context, userID, imageID int64) (*domain.GeneratedImage, error) {
	return w.loadOwnedImage(ctx, userID, imageID)
}

// KeepImage attaches a generated image to a post draft (the web UI's 💾
// Keep action), mirroring the Telegram bot's keepImage: when postDraftID is
// 0 the image's own draft is used if it already has one, otherwise a new
// draft is created from the image prompt (standalone media).
func (w *WebUseCase) KeepImage(ctx context.Context, userID, imageID, postDraftID int64) error {
	img, err := w.loadOwnedImage(ctx, userID, imageID)
	if err != nil {
		return err
	}
	if postDraftID == 0 {
		if img.PostDraftID != nil {
			postDraftID = *img.PostDraftID
		} else {
			draft, err := w.createDraftFromMedia(ctx, userID, img.ClientID, img.Prompt)
			if err != nil {
				return err
			}
			postDraftID = draft.ID
		}
	} else if _, err := w.loadOwnedDraft(ctx, userID, postDraftID); err != nil {
		return err
	}
	return w.generatedImages.AttachToPostDraft(ctx, imageID, postDraftID)
}

// DiscardImage deletes a generated image's DB row and its on-disk file
// (the web UI's 🚫 Discard action).
func (w *WebUseCase) DiscardImage(ctx context.Context, userID, imageID int64) error {
	img, err := w.loadOwnedImage(ctx, userID, imageID)
	if err != nil {
		return err
	}
	if err := w.generatedImages.Delete(ctx, imageID); err != nil {
		return err
	}
	if img.FilePath != "" {
		_ = imagestore.Delete(img.FilePath)
	}
	return nil
}

// --- Videos ----------------------------------------------------------

// VideoGenerationInput is the request to start a video generation, shared by
// the "generate from an existing image" flow and the standalone video
// wizard (uploaded source image or short video whose last frame is used).
type VideoGenerationInput struct {
	UserID int64
	// ImageID references an owned generated image (image-to-video).
	ImageID int64
	// ClientID is required when ImageID is 0 (uploaded source media).
	ClientID        int64
	Prompt          string
	NegativePrompt  string
	Language        string
	Model           string
	DurationSeconds int
	// Standalone marks a detached generation (no post variation).
	Standalone bool
	// Source is an uploaded image or video used as the first frame when
	// ImageID is 0.
	Source        []byte
	SourceIsVideo bool
}

// GenerateVideo kicks off image-to-video generation, mirroring the bot's
// standalone video wizard and image-to-video flow. fal.ai's Wan 2.5 queue
// API has no webhook, so the row is created in
// domain.VideoStatusGenerating and the VideoProvider call (which itself
// polls fal.ai synchronously for up to ~3 minutes) runs on a background
// goroutine; the web UI polls GetVideo until the status changes.
func (w *WebUseCase) GenerateVideo(ctx context.Context, in VideoGenerationInput) (*domain.GeneratedVideo, error) {
	providerName := strings.ToLower(strings.TrimSpace(in.Model))
	if providerName == "" {
		providerName = ports.VideoProviderWan25
	}
	provider, ok := w.videoProviders[providerName]
	if !ok || provider == nil {
		if strings.TrimSpace(in.Model) != "" {
			return nil, fmt.Errorf("%w: unknown or unconfigured video model %q", ErrInvalidInput, providerName)
		}
		return nil, fmt.Errorf("no video provider configured")
	}
	duration, err := normalizeVideoDuration(in.DurationSeconds)
	if err != nil {
		return nil, err
	}

	clientID := in.ClientID
	variationIndex := imageVariationIndexStandalone
	var sourceImageID *int64
	var imageURL string
	if in.ImageID != 0 {
		img, err := w.loadOwnedImage(ctx, in.UserID, in.ImageID)
		if err != nil {
			return nil, err
		}
		clientID = img.ClientID
		variationIndex = img.VariationIndex
		sourceImageID = &img.ID
		if imageURL, err = w.resolvePublicImageURL(ctx, *img); err != nil {
			return nil, err
		}
	} else {
		if clientID == 0 {
			return nil, fmt.Errorf("%w: client_id is required when no image_id is given", ErrInvalidInput)
		}
		if _, err := w.loadOwnedClient(ctx, in.UserID, clientID); err != nil {
			return nil, err
		}
		if len(in.Source) == 0 {
			return nil, fmt.Errorf("%w: image_id or a source file is required", ErrInvalidInput)
		}
		if w.imageStore == nil {
			return nil, fmt.Errorf("image storage not configured")
		}
		if imageURL, err = w.saveVideoSourceImage(ctx, clientID, in.Source, in.SourceIsVideo); err != nil {
			return nil, err
		}
	}
	if in.Standalone {
		variationIndex = imageVariationIndexStandalone
	}
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		prompt = ports.DefaultMotionPrompt
	}

	videoEstimate := domain.ApplyMarkup(estimateVideoCostUSD(providerName, duration), w.markups(ctx)[markupKey(domain.UsageKindVideo, providerName)])
	if err := requireCredit(ctx, w.accounts, in.UserID, videoEstimate); err != nil {
		return nil, err
	}

	record := &domain.GeneratedVideo{
		ClientID:         clientID,
		UserID:           in.UserID,
		GeneratedImageID: sourceImageID,
		VariationIndex:   variationIndex,
		Provider:         provider.Name(),
		Prompt:           prompt,
		Status:           domain.VideoStatusGenerating,
	}
	if err := w.generatedVideos.Create(ctx, record); err != nil {
		return nil, fmt.Errorf("create generated video: %w", err)
	}

	req := ports.VideoGenerationRequest{
		Prompt:          prompt,
		NegativePrompt:  strings.TrimSpace(in.NegativePrompt),
		ImageURL:        imageURL,
		Lang:            in.Language,
		DurationSeconds: duration,
	}
	go w.generateVideoAsync(context.WithoutCancel(ctx), record.ID, provider, req)

	return record, nil
}

// saveVideoSourceImage persists an uploaded image, or the last frame of an
// uploaded video, and returns a publicly reachable URL for the provider.
func (w *WebUseCase) saveVideoSourceImage(ctx context.Context, clientID int64, data []byte, isVideo bool) (string, error) {
	var (
		path string
		err  error
	)
	if isVideo {
		frame, err := extractLastFrameFromVideo(data)
		if err != nil {
			return "", fmt.Errorf("%w: could not read a frame from the video", ErrInvalidInput)
		}
		path, err = w.imageStore.Save(frame, ".jpg")
		if err != nil {
			return "", fmt.Errorf("save extracted video frame: %w", err)
		}
	} else {
		ext, ok := uploadImageExtensions[sniffContentType(data)]
		if !ok {
			return "", fmt.Errorf("%w: source must be a PNG, JPEG, WebP or GIF image, or an MP4/WebM video", ErrInvalidInput)
		}
		path, err = w.imageStore.Save(data, ext)
		if err != nil {
			return "", fmt.Errorf("save video source image: %w", err)
		}
	}
	return w.resolvePublicImageURL(ctx, domain.GeneratedImage{ClientID: clientID, FilePath: path})
}

func (w *WebUseCase) generateVideoAsync(ctx context.Context, videoID int64, provider ports.VideoProvider, req ports.VideoGenerationRequest) {
	asset, err := provider.GenerateVideo(ctx, req)
	if err != nil {
		log.Printf("generate video %d (%s): %v", videoID, provider.Name(), err)
		_ = w.generatedVideos.UpdateResult(ctx, videoID, "", nil, domain.VideoStatusFailed)
		return
	}

	absPath, err := w.videoStore.Save(asset.Data, asset.Extension)
	if err != nil {
		log.Printf("generate video %d: save file: %v", videoID, err)
		_ = w.generatedVideos.UpdateResult(ctx, videoID, "", nil, domain.VideoStatusFailed)
		return
	}

	_ = w.generatedVideos.UpdateResult(ctx, videoID, absPath, asset.CostUSD, domain.VideoStatusCached)
}

func (w *WebUseCase) ListVideos(ctx context.Context, userID, clientID int64) ([]domain.GeneratedVideo, error) {
	if _, err := w.loadOwnedClient(ctx, userID, clientID); err != nil {
		return nil, err
	}
	return w.generatedVideos.ListByClientID(ctx, clientID)
}

func (w *WebUseCase) loadOwnedVideo(ctx context.Context, userID, videoID int64) (*domain.GeneratedVideo, error) {
	vid, err := w.generatedVideos.FindByID(ctx, videoID)
	if err != nil {
		return nil, err
	}
	if vid.UserID != userID {
		return nil, ErrForbidden
	}
	return vid, nil
}

func (w *WebUseCase) GetVideo(ctx context.Context, userID, videoID int64) (*domain.GeneratedVideo, error) {
	return w.loadOwnedVideo(ctx, userID, videoID)
}

// KeepVideo mirrors KeepImage for generated videos.
func (w *WebUseCase) KeepVideo(ctx context.Context, userID, videoID, postDraftID int64) error {
	vid, err := w.loadOwnedVideo(ctx, userID, videoID)
	if err != nil {
		return err
	}
	if postDraftID == 0 {
		if vid.PostDraftID != nil {
			postDraftID = *vid.PostDraftID
		} else {
			draft, err := w.createDraftFromMedia(ctx, userID, vid.ClientID, vid.Prompt)
			if err != nil {
				return err
			}
			postDraftID = draft.ID
		}
	} else if _, err := w.loadOwnedDraft(ctx, userID, postDraftID); err != nil {
		return err
	}
	return w.generatedVideos.AttachToPostDraft(ctx, videoID, postDraftID)
}

// createDraftFromMedia creates a draft for a detached image/video, using the
// generation prompt as both caption and image prompt (bot keepImage/keepVideo
// semantics for standalone media).
func (w *WebUseCase) createDraftFromMedia(ctx context.Context, userID, clientID int64, prompt string) (*domain.PostDraft, error) {
	if _, err := w.loadOwnedClient(ctx, userID, clientID); err != nil {
		return nil, err
	}
	draft := &domain.PostDraft{
		ClientID:    clientID,
		UserID:      userID,
		Variation:   0,
		Caption:     prompt,
		ImagePrompt: prompt,
		Status:      domain.PostDraftStatusDraft,
	}
	if err := w.postDrafts.Create(ctx, draft); err != nil {
		return nil, fmt.Errorf("create draft from media: %w", err)
	}
	return draft, nil
}

func (w *WebUseCase) DiscardVideo(ctx context.Context, userID, videoID int64) error {
	vid, err := w.loadOwnedVideo(ctx, userID, videoID)
	if err != nil {
		return err
	}
	if err := w.generatedVideos.Delete(ctx, videoID); err != nil {
		return err
	}
	if vid.FilePath != "" {
		_ = imagestore.Delete(vid.FilePath)
	}
	return nil
}

// --- Media file access -------------------------------------------------

// OpenImageFile returns the absolute on-disk path and content type for a
// generated image owned by userID, for internal/adapters/httpapi's
// GET /api/v1/media/images/{id} handler to stream.
func (w *WebUseCase) OpenImageFile(ctx context.Context, userID, imageID int64) (path string, contentType string, err error) {
	img, err := w.loadOwnedImage(ctx, userID, imageID)
	if err != nil {
		return "", "", err
	}
	if img.FilePath == "" {
		return "", "", fmt.Errorf("image not ready")
	}
	return img.FilePath, contentTypeForExt(filepath.Ext(img.FilePath), "image/png"), nil
}

// OpenVideoFile mirrors OpenImageFile for generated videos.
func (w *WebUseCase) OpenVideoFile(ctx context.Context, userID, videoID int64) (path string, contentType string, err error) {
	vid, err := w.loadOwnedVideo(ctx, userID, videoID)
	if err != nil {
		return "", "", err
	}
	if vid.FilePath == "" {
		return "", "", fmt.Errorf("video not ready")
	}
	return vid.FilePath, contentTypeForExt(filepath.Ext(vid.FilePath), "video/mp4"), nil
}

func contentTypeForExt(ext, fallback string) string {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".png":
		return "image/png"
	case ".mov":
		return "video/quicktime"
	case ".webm":
		return "video/webm"
	case ".mp4":
		return "video/mp4"
	default:
		return fallback
	}
}

// resolvePublicImageURL mirrors BotUseCase.resolvePublicImageURL: neither
// Meta's Graph API nor fal.ai's Wan 2.5 queue API can fetch local file
// paths, so a ports.ObjectStorage adapter must be configured to produce a
// publicly reachable HTTPS URL.
func (w *WebUseCase) resolvePublicImageURL(ctx context.Context, img domain.GeneratedImage) (string, error) {
	if w.objectStorage == nil {
		return "", fmt.Errorf("no object storage adapter configured: cannot produce a public URL for a local image; configure S3_BUCKET/S3_PUBLIC_BASE_URL")
	}

	data, err := os.ReadFile(img.FilePath)
	if err != nil {
		return "", fmt.Errorf("read generated image file: %w", err)
	}

	key := fmt.Sprintf("generated-images/%d/%s", img.ClientID, filepath.Base(img.FilePath))
	return w.objectStorage.UploadPublic(ctx, key, data, contentTypeForExt(filepath.Ext(img.FilePath), "image/png"))
}

// resolvePublicVideoURL mirrors resolvePublicImageURL for videos.
func (w *WebUseCase) resolvePublicVideoURL(ctx context.Context, vid domain.GeneratedVideo) (string, error) {
	if w.objectStorage == nil {
		return "", fmt.Errorf("no object storage adapter configured: cannot produce a public URL for a local video; configure S3_BUCKET/S3_PUBLIC_BASE_URL")
	}

	data, err := os.ReadFile(vid.FilePath)
	if err != nil {
		return "", fmt.Errorf("read generated video file: %w", err)
	}

	key := fmt.Sprintf("generated-videos/%d/%s", vid.ClientID, filepath.Base(vid.FilePath))
	return w.objectStorage.UploadPublic(ctx, key, data, contentTypeForExt(filepath.Ext(vid.FilePath), "video/mp4"))
}

// SetUsageRepository enables usage recording and GetUsage.
func (w *WebUseCase) SetUsageRepository(usage ports.UsageRepository) {
	w.usage = usage
}

// SetAccounts enables credit enforcement and the admin features.
// adminTelegramIDs are always treated as admins.
func (w *WebUseCase) SetAccounts(accounts ports.AccountRepository, adminTelegramIDs []int64) {
	w.accounts = accounts
	w.adminIDs = toIDSet(adminTelegramIDs)
}

// GetUsage returns the authenticated user's spend for the current day,
// week, month and all time.
func (w *WebUseCase) GetUsage(ctx context.Context, userID int64) (*domain.UsageReport, error) {
	if w.usage == nil {
		empty := domain.UsageSummary{UserID: userID, ByKind: []domain.UsageKindTotal{}}
		return &domain.UsageReport{UserID: userID, Day: empty, Week: empty, Month: empty, Total: empty}, nil
	}
	return w.usage.Report(ctx, userID, usageBounds(time.Now()))
}

// Profile is the authenticated user's identity, role and remaining credit.
type Profile struct {
	User    *domain.User
	IsAdmin bool
	// AIConsole reports whether this user may use the AI console. It is a
	// separate permission from IsAdmin on purpose.
	AIConsole        bool
	CreditBalanceUSD float64
	// Timezone is the user's IANA timezone ("UTC" when unset).
	Timezone string
	// PreferredLanguage is the normalized UI language (en/es/ru/de).
	PreferredLanguage string
}

// GetProfile returns the authenticated user's role and credit balance.
func (w *WebUseCase) GetProfile(ctx context.Context, userID int64) (*Profile, error) {
	user, err := w.users.FindByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	p := &Profile{
		User:              user,
		IsAdmin:           w.adminIDs[user.TelegramID],
		Timezone:          "UTC",
		PreferredLanguage: string(i18n.Normalize(user.PreferredLanguage)),
	}
	if w.accounts != nil {
		acct, err := w.accounts.Get(ctx, userID)
		if err != nil {
			return nil, err
		}
		p.CreditBalanceUSD = acct.CreditBalanceUSD
		p.IsAdmin = isAdmin(w.adminIDs, user.TelegramID, acct.Role)
		p.AIConsole = w.aiConsole != nil && w.aiConsole.Allowed(user.TelegramID)
		if acct.Timezone != "" {
			p.Timezone = acct.Timezone
		}
	}
	return p, nil
}

func (w *WebUseCase) requireAdmin(ctx context.Context, userID int64) error {
	p, err := w.GetProfile(ctx, userID)
	if err != nil {
		return err
	}
	if !p.IsAdmin {
		return fmt.Errorf("%w: admin role required", ErrForbidden)
	}
	return nil
}

const (
	defaultAdminPageSize = 20
	maxAdminPageSize     = 100
)

// AdminListUsers returns one page of users (optionally filtered by query)
// and the total match count. page is 1-based.
func (w *WebUseCase) AdminListUsers(ctx context.Context, adminID int64, query string, page, pageSize int) ([]domain.AdminUserRow, int64, error) {
	if err := w.requireAdmin(ctx, adminID); err != nil {
		return nil, 0, err
	}
	if w.accounts == nil {
		return nil, 0, fmt.Errorf("accounts are not configured")
	}
	if pageSize <= 0 {
		pageSize = defaultAdminPageSize
	}
	if pageSize > maxAdminPageSize {
		pageSize = maxAdminPageSize
	}
	if page < 1 {
		page = 1
	}
	return w.accounts.ListUsers(ctx, query, pageSize, (page-1)*pageSize)
}

// AdminSetRole promotes a user to admin or demotes them back to user. The
// shared guards (no self-demotion, never the last admin) live in changeRole.
func (w *WebUseCase) AdminSetRole(ctx context.Context, adminID, targetUserID int64, role string) error {
	if err := w.requireAdmin(ctx, adminID); err != nil {
		return err
	}
	change, err := changeRole(ctx, w.accounts, adminID, targetUserID, role)
	if err != nil {
		return err
	}
	if change.From != change.To {
		logRoleChange(change, 0, 0)
	}
	return nil
}

// AdminSetCredit sets the target user's remaining credit to balanceUSD.
func (w *WebUseCase) AdminSetCredit(ctx context.Context, adminID, targetUserID int64, balanceUSD float64) error {
	if err := w.requireAdmin(ctx, adminID); err != nil {
		return err
	}
	if !validCredit(balanceUSD) {
		return ErrInvalidCredit
	}
	if w.accounts == nil {
		return fmt.Errorf("accounts are not configured")
	}
	return w.accounts.SetCreditBalance(ctx, targetUserID, math.Round(balanceUSD*1e6)/1e6)
}
