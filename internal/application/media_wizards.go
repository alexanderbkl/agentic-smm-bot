package application

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

type standaloneVideoWizardStage int

const (
	standaloneVideoWizardStageAwaitingMedia standaloneVideoWizardStage = iota
	standaloneVideoWizardStageAwaitingPrompt
	standaloneVideoWizardStageAwaitingNegativePrompt
	standaloneVideoWizardStageAwaitingDuration
)

type standaloneVideoWizardState struct {
	clientID        int64
	userID          int64
	lang            i18n.Language
	stage           standaloneVideoWizardStage
	sourceImage     string
	prompt          string
	negativePrompt  string
	durationSeconds int
	providerName    string
}

type imageToVideoWizardStage int

const (
	imageToVideoWizardStageAwaitingPrompt imageToVideoWizardStage = iota
	imageToVideoWizardStageAwaitingNegativePrompt
	imageToVideoWizardStageAwaitingDuration
	// Review stages of the "AI prompts" flow: the user decides with
	// Keep/Modify buttons, and typed text is the custom description.
	imageToVideoWizardStageReviewMotion
	imageToVideoWizardStageAwaitingMotionInstructions
	imageToVideoWizardStageReviewNegative
	imageToVideoWizardStageAwaitingNegativeInstructions
)

type imageToVideoWizardState struct {
	imageID         int64
	userID          int64
	lang            i18n.Language
	stage           imageToVideoWizardStage
	prompt          string
	negativePrompt  string
	durationSeconds int
	// auto means the motion/negative prompts are LLM-generated, so the
	// wizard only collects the duration.
	auto bool
	// img/imageURL/provider are resolved once the LLM prompts are
	// generated, and reused when the video generation finally starts.
	img          *domain.GeneratedImage
	imageURL     string
	provider     ports.VideoProvider
	providerName string
}

type standaloneImageWizardState struct {
	clientID int64
	userID   int64
	lang     i18n.Language
	// providerName is the image model picked by the user ("" = default).
	providerName string
}

const (
	imageModeGenerate     = "gen"
	imageModeFromExamples = "ex"
	imageModeEdit         = "edit"
)

// resolveImageProvider returns the named image provider, or the default one
// (DALL-E first) when name is empty; nil when none is available.
func (u *BotUseCase) resolveImageProvider(name string) ports.ImageProvider {
	if name != "" {
		return u.imageProviders[name]
	}
	return defaultImageProvider(u.imageProviders)
}

// askImageProvider lets the user pick the image model before an image flow
// starts (skipped when at most one is configured).
func (u *BotUseCase) askImageProvider(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64, mode string) error {
	if len(u.imageProviders) <= 1 {
		return u.startImageFlow(ctx, chatID, tgUser, clientID, mode, "")
	}
	_, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	var rows [][]ports.InlineButton
	for _, p := range u.availableImageProviders() {
		rows = append(rows, []ports.InlineButton{{
			Text:         u.providerDisplayName(p.Name()) + priceSuffix(estimateImageCostUSD(p.Name())),
			CallbackData: fmt.Sprintf("%s:%s:%d:%s", cbClientImageProvider, mode, clientID, p.Name()),
		}})
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "image.choose_provider"), rows)
}

func (u *BotUseCase) startImageFlowWithProvider(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	parts := strings.SplitN(payload, ":", 3)
	if len(parts) != 3 {
		return fmt.Errorf("invalid image provider payload: %q", payload)
	}
	clientID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return fmt.Errorf("parse client id from %q: %w", payload, err)
	}
	if _, ok := u.imageProviders[parts[2]]; !ok {
		return fmt.Errorf("unknown image provider: %q", parts[2])
	}
	return u.startImageFlow(ctx, chatID, tgUser, clientID, parts[0], parts[2])
}

func (u *BotUseCase) startImageFlow(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64, mode, providerName string) error {
	switch mode {
	case imageModeGenerate:
		return u.startStandaloneImageWizard(ctx, chatID, tgUser, clientID, providerName)
	case imageModeFromExamples:
		return u.startImageWizard(ctx, chatID, tgUser, clientID, imageWizardModeFromExamples, providerName)
	case imageModeEdit:
		return u.startImageWizard(ctx, chatID, tgUser, clientID, imageWizardModeEdit, providerName)
	}
	return fmt.Errorf("unknown image mode: %q", mode)
}

type postMediaUploadWizardState struct {
	clientID       int64
	userID         int64
	lang           i18n.Language
	variationIndex int
}

// askStandaloneVideoProvider lets the user pick the video model before the
// standalone video wizard starts (skipped when only one is configured).
func (u *BotUseCase) askStandaloneVideoProvider(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	if len(u.videoProviders) <= 1 {
		return u.startStandaloneVideoWizard(ctx, chatID, tgUser, clientID, "")
	}
	_, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	rows := make([][]ports.InlineButton, 0, len(u.videoProviders))
	for _, name := range u.sortedVideoProviderNames() {
		rows = append(rows, []ports.InlineButton{{
			Text:         videoProviderButtonText(lang, name),
			CallbackData: fmt.Sprintf("%s:%d:%s", cbVideoStandaloneProvider, clientID, name),
		}})
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "video.choose_provider"), rows)
}

func (u *BotUseCase) startStandaloneVideoWizardWithProvider(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	parts := strings.SplitN(payload, ":", 2)
	if len(parts) != 2 {
		return fmt.Errorf("invalid standalone video provider payload: %q", payload)
	}
	clientID, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return fmt.Errorf("parse client id from %q: %w", payload, err)
	}
	return u.startStandaloneVideoWizard(ctx, chatID, tgUser, clientID, parts[1])
}

func (u *BotUseCase) startStandaloneVideoWizard(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64, providerName string) error {
	_, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	u.setStandaloneVideoWizard(chatID, &standaloneVideoWizardState{
		clientID: clientID,
		userID:   user.ID,
		lang:     lang,
		stage:    standaloneVideoWizardStageAwaitingMedia,

		providerName: providerName,
	})
	return u.tg.SendMessage(chatID, i18n.T(lang, "wizard.video.start"))
}

func (u *BotUseCase) handleStandaloneVideoWizardText(ctx context.Context, chatID int64, text string) (bool, error) {
	state, ok := u.getStandaloneVideoWizard(chatID)
	if !ok {
		return false, nil
	}
	trimmed := strings.TrimSpace(text)
	if strings.EqualFold(trimmed, "/cancel") {
		u.clearStandaloneVideoWizard(chatID)
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.cancelled"))
	}
	switch state.stage {
	case standaloneVideoWizardStageAwaitingMedia:
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.video.awaiting_media"))
	case standaloneVideoWizardStageAwaitingPrompt:
		if strings.EqualFold(trimmed, "/skip") || trimmed == "" {
			state.prompt = ports.DefaultMotionPrompt
		} else {
			state.prompt = trimmed
		}
		state.stage = standaloneVideoWizardStageAwaitingNegativePrompt
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.video.ask_negative_prompt"))
	case standaloneVideoWizardStageAwaitingNegativePrompt:
		if strings.EqualFold(trimmed, "/skip") {
			trimmed = ""
		}
		state.negativePrompt = trimmed
		state.stage = standaloneVideoWizardStageAwaitingDuration
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.video.ask_duration"))
	case standaloneVideoWizardStageAwaitingDuration:
		duration, ok := parseWizardDurationSeconds(trimmed)
		if !ok {
			return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.video.invalid_duration"))
		}
		state.durationSeconds = duration
		u.clearStandaloneVideoWizard(chatID)
		return true, u.finishStandaloneVideoWizard(ctx, chatID, state)
	default:
		return true, nil
	}
}

func (u *BotUseCase) handleStandaloneVideoWizardPhoto(ctx context.Context, chatID int64, fileID string) (bool, error) {
	state, ok := u.getStandaloneVideoWizard(chatID)
	if !ok || state.stage != standaloneVideoWizardStageAwaitingMedia {
		return false, nil
	}
	data, err := u.tg.DownloadFile(fileID)
	if err != nil {
		return true, fmt.Errorf("download standalone video wizard photo: %w", err)
	}
	absPath, err := u.imageStore.Save(data, ".jpg")
	if err != nil {
		return true, fmt.Errorf("save standalone video wizard photo: %w", err)
	}
	state.sourceImage = absPath
	state.stage = standaloneVideoWizardStageAwaitingPrompt
	return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.video.ask_prompt"))
}

func (u *BotUseCase) HandleWizardVideo(ctx context.Context, chatID int64, fileID string) (bool, error) {
	if handled, err := u.handlePostMediaUploadWizardVideo(ctx, chatID, fileID); handled || err != nil {
		return handled, err
	}
	if handled, err := u.handleEditPostWizardMedia(ctx, chatID, fileID, true); handled || err != nil {
		return handled, err
	}
	if handled, err := u.handlePlanMedia(ctx, chatID, fileID, true); handled || err != nil {
		return handled, err
	}
	return u.handleStandaloneVideoWizardVideo(ctx, chatID, fileID)
}

func (u *BotUseCase) handleStandaloneVideoWizardVideo(ctx context.Context, chatID int64, fileID string) (bool, error) {
	state, ok := u.getStandaloneVideoWizard(chatID)
	if !ok || state.stage != standaloneVideoWizardStageAwaitingMedia {
		return false, nil
	}
	data, err := u.tg.DownloadFile(fileID)
	if err != nil {
		return true, fmt.Errorf("download standalone video wizard video: %w", err)
	}
	frameBytes, err := extractLastFrameFromVideo(data)
	if err != nil {
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.video.frame_extraction_failed"))
	}
	absPath, err := u.imageStore.Save(frameBytes, ".jpg")
	if err != nil {
		return true, fmt.Errorf("save standalone video wizard extracted frame: %w", err)
	}
	state.sourceImage = absPath
	state.stage = standaloneVideoWizardStageAwaitingPrompt
	return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.video.ask_prompt"))
}

func (u *BotUseCase) finishStandaloneVideoWizard(ctx context.Context, chatID int64, state *standaloneVideoWizardState) error {
	provider, err := u.videoProviderByName(state.providerName)
	if err != nil {
		return err
	}
	if ok, err := u.ensureCredit(ctx, chatID, state.lang, state.userID, estimateVideoCostUSD(provider.Name(), state.durationSeconds)); err != nil || !ok {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "video.generating", u.providerDisplayName(provider.Name()))+"\n"+estCostLine(state.lang, estimateVideoCostUSD(provider.Name(), state.durationSeconds))); err != nil {
		return err
	}
	imageURL, err := u.resolvePublicImageURL(ctx, domain.GeneratedImage{
		ClientID: state.clientID,
		FilePath: state.sourceImage,
	})
	if err != nil {
		return err
	}

	u.runAsync(func() {
		u.finishStandaloneVideoWizardAsync(ctx, chatID, state, provider, imageURL)
	})
	return nil
}

// finishStandaloneVideoWizardAsync performs the actual
// ports.VideoProvider.GenerateVideo call and persistence/reply, run on a
// background goroutine by finishStandaloneVideoWizard (see runAsync).
func (u *BotUseCase) finishStandaloneVideoWizardAsync(ctx context.Context, chatID int64, state *standaloneVideoWizardState, provider ports.VideoProvider, imageURL string) {
	// A scene-level prompt needs a new still first, otherwise the provider just
	// pans over the old one. Done here, off the update loop: generating the
	// still takes as long as any other image.
	prompt := state.prompt
	if upgraded := u.prepareVideoSource(ctx, chatID, state.userID, state.clientID, state.lang, state.prompt, imageURL); upgraded != imageURL {
		imageURL = upgraded
		prompt = motionPromptForScene()
	}

	genCtx, cancel := context.WithTimeout(ctx, videoGenerationTimeout)
	defer cancel()
	stopKeepAlive := u.startVideoKeepAlive(genCtx, chatID, state.lang)
	asset, err := provider.GenerateVideo(genCtx, ports.VideoGenerationRequest{
		Prompt:          prompt,
		NegativePrompt:  state.negativePrompt,
		ImageURL:        imageURL,
		Lang:            string(state.lang),
		DurationSeconds: state.durationSeconds,
	})
	stopKeepAlive()
	if err != nil {
		if handledErr := u.handleModerationGenerationError(ctx, chatID, state.lang, state.prompt, err); handledErr == nil {
			return
		}
		log.Printf("generate standalone video failed (chat %d, duration %ds): %v", chatID, state.durationSeconds, err)
		_ = u.tg.SendMessage(chatID, i18n.T(state.lang, "video.generation_failed"))
		return
	}
	absPath, err := u.videoStore.Save(asset.Data, asset.Extension)
	if err != nil {
		log.Printf("save generated video (chat %d): %v", chatID, err)
		_ = u.tg.SendMessage(chatID, i18n.T(state.lang, "video.generation_failed"))
		return
	}
	record := &domain.GeneratedVideo{
		ClientID:       state.clientID,
		UserID:         state.userID,
		VariationIndex: imageVariationIndexStandalone,
		Provider:       provider.Name(),
		Prompt:         state.prompt,
		FilePath:       absPath,
		CostUSD:        asset.CostUSD,
		Status:         domain.VideoStatusCached,
	}
	if err := u.generatedVideos.Create(ctx, record); err != nil {
		log.Printf("persist generated video (chat %d): %v", chatID, err)
		_ = u.tg.SendMessage(chatID, i18n.T(state.lang, "video.generation_failed"))
		return
	}
	caption := withActualCost(state.lang, i18n.T(state.lang, "video.generated_caption", u.providerDisplayName(provider.Name())), asset.CostUSD)
	rows := [][]ports.InlineButton{
		{{Text: i18n.T(state.lang, "button.keep_video"), CallbackData: fmt.Sprintf("%s:%d", cbVidKeep, record.ID)}},
		{{Text: i18n.T(state.lang, "button.discard_video"), CallbackData: fmt.Sprintf("%s:%d", cbVidDiscard, record.ID)}},
	}
	_ = u.tg.SendVideoWithInlineKeyboard(chatID, asset.Data, filepath.Base(absPath), caption, rows)
}

// startStandaloneImageWizard begins the "Generate Image" (from scratch,
// detached from any post draft) conversation, prompting for the text
// prompt to generate the image from, mirroring startStandaloneVideoWizard.
func (u *BotUseCase) startStandaloneImageWizard(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64, providerName string) error {
	_, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	u.setStandaloneImageWizard(chatID, &standaloneImageWizardState{
		clientID:     clientID,
		userID:       user.ID,
		lang:         lang,
		providerName: providerName,
	})
	return u.tg.SendMessage(chatID, i18n.T(lang, "wizard.standalone_image.start"))
}

// handleStandaloneImageWizardText consumes the free-text prompt for an
// in-progress standalone image generation wizard, if one is active for the
// chat. Generation runs in a background goroutine (see Feature 3 non
// -blocking media generation) so the Telegram long-poll loop is not
// blocked while the image provider call is in flight.
func (u *BotUseCase) handleStandaloneImageWizardText(ctx context.Context, chatID int64, text string) (bool, error) {
	state, ok := u.getStandaloneImageWizard(chatID)
	if !ok {
		return false, nil
	}
	trimmed := strings.TrimSpace(text)
	if strings.EqualFold(trimmed, "/cancel") {
		u.clearStandaloneImageWizard(chatID)
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.cancelled"))
	}
	u.clearStandaloneImageWizard(chatID)

	provider := u.resolveImageProvider(state.providerName)
	if provider == nil {
		return true, fmt.Errorf("image provider %q not configured", state.providerName)
	}
	if ok, err := u.ensureCredit(ctx, chatID, state.lang, state.userID, estimateImageCostUSD(provider.Name())); err != nil || !ok {
		return true, err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "image.generating", u.providerDisplayName(provider.Name()))); err != nil {
		return true, err
	}

	u.runAsync(func() {
		u.finishStandaloneImageWizard(context.Background(), chatID, state, provider, trimmed)
	})
	return true, nil
}

// finishStandaloneImageWizard calls ports.ImageProvider.GenerateImage with
// the wizard's collected prompt (no source photos, unlike finishImageWizard)
// and persists the result with PostDraftID left nil and Status explicitly
// set to domain.ImageStatusSaved, per the "standalone detached image
// generation" requirement. It replies with Attach-to-new-draft/Discard/
// Generate-video buttons instead of the usual Keep/Discard pair, since the
// image isn't tied to any post draft yet.
func (u *BotUseCase) finishStandaloneImageWizard(ctx context.Context, chatID int64, state *standaloneImageWizardState, provider ports.ImageProvider, prompt string) {
	asset, err := provider.GenerateImage(ctx, ports.ImageGenerationRequest{
		Prompt: prompt,
		Lang:   string(state.lang),
	})
	if err != nil {
		log.Printf("generate standalone image: provider %s failed for chat %d: %v", provider.Name(), chatID, err)
		if handledErr := u.handleModerationGenerationError(ctx, chatID, state.lang, prompt, err); handledErr == nil {
			return
		}
		_ = errors.Join(fmt.Errorf("generate standalone image: %w", err), u.tg.SendMessage(chatID, i18n.T(state.lang, "image.generation_failed")))
		return
	}

	absPath, err := u.imageStore.Save(asset.Data, asset.Extension)
	if err != nil {
		_ = u.tg.SendMessage(chatID, i18n.T(state.lang, "image.generation_failed"))
		return
	}

	record := &domain.GeneratedImage{
		ClientID:       state.clientID,
		UserID:         state.userID,
		PostDraftID:    nil,
		VariationIndex: imageVariationIndexStandalone,
		Provider:       provider.Name(),
		Prompt:         prompt,
		FilePath:       absPath,
		CostUSD:        asset.CostUSD,
		Status:         domain.ImageStatusSaved,
	}
	if err := u.generatedImages.Create(ctx, record); err != nil {
		_ = u.tg.SendMessage(chatID, i18n.T(state.lang, "image.generation_failed"))
		return
	}

	caption := withActualCost(state.lang, i18n.T(state.lang, "image.generated_caption", u.providerDisplayName(provider.Name())), asset.CostUSD)
	rows := [][]ports.InlineButton{
		{{Text: i18n.T(state.lang, "button.attach_new_draft"), CallbackData: fmt.Sprintf("%s:%d", cbImgKeep, record.ID)}},
		{{Text: i18n.T(state.lang, "button.discard_image"), CallbackData: fmt.Sprintf("%s:%d", cbImgDiscard, record.ID)}},
		{
			{Text: i18n.T(state.lang, "button.generate_video"), CallbackData: fmt.Sprintf("%s:%d:%s", cbVidGenerate, record.ID, ports.VideoProviderWan25)},
		},
	}
	_ = u.tg.SendPhotoWithInlineKeyboard(chatID, asset.Data, filepath.Base(absPath), caption, rows)
}

func (u *BotUseCase) setStandaloneImageWizard(chatID int64, state *standaloneImageWizardState) {
	u.standaloneImageWizardsMu.Lock()
	defer u.standaloneImageWizardsMu.Unlock()
	u.standaloneImageWizards[chatID] = state
}

func (u *BotUseCase) getStandaloneImageWizard(chatID int64) (*standaloneImageWizardState, bool) {
	u.standaloneImageWizardsMu.Lock()
	defer u.standaloneImageWizardsMu.Unlock()
	state, ok := u.standaloneImageWizards[chatID]
	return state, ok
}

func (u *BotUseCase) clearStandaloneImageWizard(chatID int64) {
	u.standaloneImageWizardsMu.Lock()
	defer u.standaloneImageWizardsMu.Unlock()
	delete(u.standaloneImageWizards, chatID)
}

func (u *BotUseCase) startPostMediaUploadWizard(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	parts := strings.SplitN(payload, ":", 2)
	if len(parts) != 2 {
		return fmt.Errorf("invalid post media upload payload: %q", payload)
	}
	variationIndex, err := strconv.Atoi(parts[0])
	if err != nil {
		return fmt.Errorf("parse variation index from %q: %w", payload, err)
	}
	if variationIndex < 0 || variationIndex > 2 {
		return fmt.Errorf("invalid variation index: %d", variationIndex)
	}
	clientID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return fmt.Errorf("parse client id from %q: %w", payload, err)
	}
	_, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	u.setPostMediaUploadWizard(chatID, &postMediaUploadWizardState{
		clientID:       clientID,
		userID:         user.ID,
		lang:           lang,
		variationIndex: variationIndex,
	})
	return u.tg.SendMessage(chatID, i18n.T(lang, "wizard.post_media.start"))
}

func (u *BotUseCase) handlePostMediaUploadWizardText(_ context.Context, chatID int64, text string) (bool, error) {
	state, ok := u.getPostMediaUploadWizard(chatID)
	if !ok {
		return false, nil
	}
	if strings.EqualFold(strings.TrimSpace(text), "/cancel") {
		u.clearPostMediaUploadWizard(chatID)
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.cancelled"))
	}
	return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.post_media.awaiting_media"))
}

func (u *BotUseCase) handlePostMediaUploadWizardPhoto(ctx context.Context, chatID int64, fileID string) (bool, error) {
	state, ok := u.getPostMediaUploadWizard(chatID)
	if !ok {
		return false, nil
	}
	data, err := u.tg.DownloadFile(fileID)
	if err != nil {
		return true, fmt.Errorf("download post media photo: %w", err)
	}
	draft, err := u.createPostDraftFromCache(ctx, chatID, state.userID, state.clientID, state.variationIndex)
	if err != nil {
		if errors.Is(err, errSessionExpired) {
			u.clearPostMediaUploadWizard(chatID)
			return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "create_post.session_expired"))
		}
		return true, err
	}
	absPath, err := u.imageStore.Save(data, ".jpg")
	if err != nil {
		return true, fmt.Errorf("save uploaded post media photo: %w", err)
	}
	postDraftID := draft.ID
	record := &domain.GeneratedImage{
		ClientID:       state.clientID,
		UserID:         state.userID,
		PostDraftID:    &postDraftID,
		VariationIndex: state.variationIndex,
		Provider:       ports.MediaProviderUserUpload,
		Prompt:         draft.ImagePrompt,
		FilePath:       absPath,
		Status:         domain.ImageStatusSaved,
	}
	if err := u.generatedImages.Create(ctx, record); err != nil {
		return true, fmt.Errorf("persist uploaded post image: %w", err)
	}
	u.clearPostMediaUploadWizard(chatID)
	return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "post_media.uploaded_image"))
}

func (u *BotUseCase) handlePostMediaUploadWizardVideo(ctx context.Context, chatID int64, fileID string) (bool, error) {
	state, ok := u.getPostMediaUploadWizard(chatID)
	if !ok {
		return false, nil
	}
	data, err := u.tg.DownloadFile(fileID)
	if err != nil {
		return true, fmt.Errorf("download post media video: %w", err)
	}
	draft, err := u.createPostDraftFromCache(ctx, chatID, state.userID, state.clientID, state.variationIndex)
	if err != nil {
		if errors.Is(err, errSessionExpired) {
			u.clearPostMediaUploadWizard(chatID)
			return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "create_post.session_expired"))
		}
		return true, err
	}
	absPath, err := u.videoStore.Save(data, ".mp4")
	if err != nil {
		return true, fmt.Errorf("save uploaded post media video: %w", err)
	}
	postDraftID := draft.ID
	record := &domain.GeneratedVideo{
		ClientID:       state.clientID,
		UserID:         state.userID,
		PostDraftID:    &postDraftID,
		VariationIndex: state.variationIndex,
		Provider:       ports.MediaProviderUserUpload,
		Prompt:         draft.ImagePrompt,
		FilePath:       absPath,
		Status:         domain.VideoStatusSaved,
	}
	if err := u.generatedVideos.Create(ctx, record); err != nil {
		return true, fmt.Errorf("persist uploaded post video: %w", err)
	}
	u.clearPostMediaUploadWizard(chatID)
	return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "post_media.uploaded_video"))
}

func (u *BotUseCase) sortedVideoProviderNames() []string {
	names := make([]string, 0, len(u.videoProviders))
	for name := range u.videoProviders {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (u *BotUseCase) defaultVideoProvider() (ports.VideoProvider, error) {
	names := u.sortedVideoProviderNames()
	if len(names) == 0 {
		return nil, fmt.Errorf("no video providers configured")
	}
	return u.videoProviders[names[0]], nil
}

// videoProviderByName returns the user-selected video provider, falling back
// to the default one when name is empty or unknown.
func (u *BotUseCase) videoProviderByName(name string) (ports.VideoProvider, error) {
	if p, ok := u.videoProviders[name]; ok && p != nil {
		return p, nil
	}
	return u.defaultVideoProvider()
}

func extractLastFrameFromVideo(videoBytes []byte) ([]byte, error) {
	tmpDir, err := os.MkdirTemp("", "agentic-smm-bot-video-frame-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir for frame extraction: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	inputPath := filepath.Join(tmpDir, "input.mp4")
	outputPath := filepath.Join(tmpDir, "last-frame.jpg")
	if err := os.WriteFile(inputPath, videoBytes, 0o600); err != nil {
		return nil, fmt.Errorf("write input video for frame extraction: %w", err)
	}

	cmd := exec.Command("ffmpeg", "-sseof", "-1", "-i", inputPath, "-update", "1", "-q:v", "2", outputPath, "-y")
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("extract last frame from video: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	frameBytes, err := os.ReadFile(outputPath)
	if err != nil {
		return nil, fmt.Errorf("read extracted frame: %w", err)
	}
	if len(frameBytes) == 0 {
		return nil, fmt.Errorf("extracted frame is empty")
	}
	return frameBytes, nil
}

// parseWizardDurationSeconds parses a user-entered custom video duration
// for the standalone/image-to-video wizards. An empty string or "/skip"
// falls back to the default 5s single-chunk duration; otherwise the
// value must be a whole number of seconds within
// [ports.MinVideoDurationSeconds, ports.MaxVideoDurationSeconds].
// FalWan25Provider.GenerateVideo further rounds down to the nearest
// ports.VideoDurationStepSeconds internally, but validating here lets the
// wizard give the user immediate, specific feedback instead of silently
// truncating.
func parseWizardDurationSeconds(text string) (int, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.EqualFold(trimmed, "/skip") {
		return 5, true
	}
	value, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, false
	}
	if value < ports.MinVideoDurationSeconds || value > ports.MaxVideoDurationSeconds {
		return 0, false
	}
	if value%ports.VideoDurationStepSeconds != 0 {
		return 0, false
	}
	return value, true
}

func (u *BotUseCase) setStandaloneVideoWizard(chatID int64, state *standaloneVideoWizardState) {
	u.standaloneVideoWizardsMu.Lock()
	defer u.standaloneVideoWizardsMu.Unlock()
	u.standaloneVideoWizards[chatID] = state
}

func (u *BotUseCase) getStandaloneVideoWizard(chatID int64) (*standaloneVideoWizardState, bool) {
	u.standaloneVideoWizardsMu.Lock()
	defer u.standaloneVideoWizardsMu.Unlock()
	state, ok := u.standaloneVideoWizards[chatID]
	return state, ok
}

func (u *BotUseCase) clearStandaloneVideoWizard(chatID int64) {
	u.standaloneVideoWizardsMu.Lock()
	defer u.standaloneVideoWizardsMu.Unlock()
	delete(u.standaloneVideoWizards, chatID)
}

func (u *BotUseCase) startImageToVideoWizard(ctx context.Context, chatID int64, imageID int64, tgUser TelegramUser, providerName string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	u.setImageToVideoWizard(chatID, &imageToVideoWizardState{
		imageID: imageID,
		userID:  user.ID,
		lang:    lang,
		stage:   imageToVideoWizardStageAwaitingPrompt,

		providerName: providerName,
	})
	return u.tg.SendMessage(chatID, i18n.T(lang, "wizard.imagevideo.ask_prompt"))
}

func (u *BotUseCase) handleImageToVideoWizardText(ctx context.Context, chatID int64, text string) (bool, error) {
	state, ok := u.getImageToVideoWizard(chatID)
	if !ok {
		return false, nil
	}
	trimmed := strings.TrimSpace(text)
	if strings.EqualFold(trimmed, "/cancel") {
		u.clearImageToVideoWizard(chatID)
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.cancelled"))
	}
	switch state.stage {
	case imageToVideoWizardStageAwaitingMotionInstructions, imageToVideoWizardStageAwaitingNegativeInstructions:
		return true, u.refineVideoPrompt(ctx, chatID, state, trimmed)
	case imageToVideoWizardStageReviewMotion, imageToVideoWizardStageReviewNegative:
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "video.prompt.use_buttons"))
	case imageToVideoWizardStageAwaitingPrompt:
		if strings.EqualFold(trimmed, "/skip") || trimmed == "" {
			state.prompt = ports.DefaultMotionPrompt
		} else {
			state.prompt = trimmed
		}
		state.stage = imageToVideoWizardStageAwaitingNegativePrompt
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.imagevideo.ask_negative_prompt"))
	case imageToVideoWizardStageAwaitingNegativePrompt:
		if strings.EqualFold(trimmed, "/skip") {
			trimmed = ""
		}
		state.negativePrompt = trimmed
		state.stage = imageToVideoWizardStageAwaitingDuration
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.imagevideo.ask_duration"))
	case imageToVideoWizardStageAwaitingDuration:
		duration, ok := parseWizardDurationSeconds(trimmed)
		if !ok {
			return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.imagevideo.invalid_duration"))
		}
		state.durationSeconds = duration
		u.clearImageToVideoWizard(chatID)
		if state.auto {
			return true, u.finishImageToVideoAuto(ctx, chatID, state)
		}
		return true, u.finishImageToVideoWizard(ctx, chatID, state)
	default:
		return true, nil
	}
}

func (u *BotUseCase) finishImageToVideoWizard(ctx context.Context, chatID int64, state *imageToVideoWizardState) error {
	provider, err := u.videoProviderByName(state.providerName)
	if err != nil {
		return err
	}
	if ok, err := u.ensureCredit(ctx, chatID, state.lang, state.userID, estimateVideoCostUSD(provider.Name(), state.durationSeconds)); err != nil || !ok {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "video.generating", u.providerDisplayName(provider.Name()))+"\n"+estCostLine(state.lang, estimateVideoCostUSD(provider.Name(), state.durationSeconds))); err != nil {
		return err
	}

	img, err := u.generatedImages.FindByID(ctx, state.imageID)
	if err != nil {
		if errors.Is(err, domain.ErrGeneratedImageNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(state.lang, "image.not_found"))
		}
		return fmt.Errorf("find generated image: %w", err)
	}

	imageURL, err := u.resolvePublicImageURL(ctx, *img)
	if err != nil {
		log.Printf("resolve public image url for video (image %d): %v", state.imageID, err)
		return u.tg.SendMessage(chatID, i18n.T(state.lang, "video.generation_failed"))
	}

	u.runAsync(func() {
		u.finishImageToVideoWizardAsync(ctx, chatID, state, provider, img, imageURL)
	})
	return nil
}

// finishImageToVideoWizardAsync performs the actual
// ports.VideoProvider.GenerateVideo call and persistence/reply, run on a
// background goroutine by finishImageToVideoWizard (see runAsync).
func (u *BotUseCase) finishImageToVideoWizardAsync(ctx context.Context, chatID int64, state *imageToVideoWizardState, provider ports.VideoProvider, img *domain.GeneratedImage, imageURL string) {
	// On-screen action cannot be produced by animating the existing still, so
	// build the scene first. Background work: the render is already async.
	prompt := state.prompt
	if upgraded := u.prepareVideoSource(ctx, chatID, state.userID, img.ClientID, state.lang, state.prompt, imageURL); upgraded != imageURL {
		imageURL = upgraded
		prompt = motionPromptForScene()
	}

	genCtx, cancel := context.WithTimeout(ctx, videoGenerationTimeout)
	defer cancel()
	stopKeepAlive := u.startVideoKeepAlive(genCtx, chatID, state.lang)
	asset, err := provider.GenerateVideo(genCtx, ports.VideoGenerationRequest{
		Prompt:          prompt,
		NegativePrompt:  state.negativePrompt,
		ImageURL:        imageURL,
		Lang:            string(state.lang),
		DurationSeconds: state.durationSeconds,
	})
	stopKeepAlive()
	if err != nil {
		if handledErr := u.handleModerationGenerationError(ctx, chatID, state.lang, state.prompt, err); handledErr == nil {
			return
		}
		log.Printf("generate video failed (chat %d, image %d, duration %ds): %v", chatID, state.imageID, state.durationSeconds, err)
		_ = u.tg.SendMessage(chatID, i18n.T(state.lang, "video.generation_failed"))
		return
	}

	absPath, err := u.videoStore.Save(asset.Data, asset.Extension)
	if err != nil {
		log.Printf("save generated video (chat %d): %v", chatID, err)
		_ = u.tg.SendMessage(chatID, i18n.T(state.lang, "video.generation_failed"))
		return
	}

	record := &domain.GeneratedVideo{
		ClientID:         img.ClientID,
		UserID:           state.userID,
		GeneratedImageID: &state.imageID,
		VariationIndex:   img.VariationIndex,
		Provider:         provider.Name(),
		Prompt:           state.prompt,
		FilePath:         absPath,
		CostUSD:          asset.CostUSD,
		Status:           domain.VideoStatusCached,
	}
	if err := u.generatedVideos.Create(ctx, record); err != nil {
		log.Printf("persist generated video (chat %d): %v", chatID, err)
		_ = u.tg.SendMessage(chatID, i18n.T(state.lang, "video.generation_failed"))
		return
	}

	caption := withActualCost(state.lang, i18n.T(state.lang, "video.generated_caption", u.providerDisplayName(provider.Name())), asset.CostUSD)
	rows := [][]ports.InlineButton{
		{{Text: i18n.T(state.lang, "button.keep_video"), CallbackData: fmt.Sprintf("%s:%d", cbVidKeep, record.ID)}},
		{{Text: i18n.T(state.lang, "button.discard_video"), CallbackData: fmt.Sprintf("%s:%d", cbVidDiscard, record.ID)}},
	}
	_ = u.tg.SendVideoWithInlineKeyboard(chatID, asset.Data, filepath.Base(absPath), caption, rows)
}

func (u *BotUseCase) setImageToVideoWizard(chatID int64, state *imageToVideoWizardState) {
	u.imageToVideoWizardsMu.Lock()
	defer u.imageToVideoWizardsMu.Unlock()
	u.imageToVideoWizards[chatID] = state
}

func (u *BotUseCase) getImageToVideoWizard(chatID int64) (*imageToVideoWizardState, bool) {
	u.imageToVideoWizardsMu.Lock()
	defer u.imageToVideoWizardsMu.Unlock()
	state, ok := u.imageToVideoWizards[chatID]
	return state, ok
}

func (u *BotUseCase) clearImageToVideoWizard(chatID int64) {
	u.imageToVideoWizardsMu.Lock()
	defer u.imageToVideoWizardsMu.Unlock()
	delete(u.imageToVideoWizards, chatID)
}

func (u *BotUseCase) setPostMediaUploadWizard(chatID int64, state *postMediaUploadWizardState) {
	u.postMediaUploadWizardsMu.Lock()
	defer u.postMediaUploadWizardsMu.Unlock()
	u.postMediaUploadWizards[chatID] = state
}

func (u *BotUseCase) getPostMediaUploadWizard(chatID int64) (*postMediaUploadWizardState, bool) {
	u.postMediaUploadWizardsMu.Lock()
	defer u.postMediaUploadWizardsMu.Unlock()
	state, ok := u.postMediaUploadWizards[chatID]
	return state, ok
}

func (u *BotUseCase) clearPostMediaUploadWizard(chatID int64) {
	u.postMediaUploadWizardsMu.Lock()
	defer u.postMediaUploadWizardsMu.Unlock()
	delete(u.postMediaUploadWizards, chatID)
}

// videoGenerationTimeout bounds a single video generation. Wan 2.5 takes
// roughly 150-250s per clip, so 12 minutes covers a 30s video (3 chunks) plus network overhead.
const videoGenerationTimeout = 12 * time.Minute

// videoKeepAliveInterval is how often the user is told the video is still
// being generated.
const videoKeepAliveInterval = 60 * time.Second

// startVideoKeepAlive periodically messages chatID while a video renders so
// the user doesn't think the bot froze. The returned func stops it.
func (u *BotUseCase) startVideoKeepAlive(ctx context.Context, chatID int64, lang i18n.Language) func() {
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(videoKeepAliveInterval)
		defer ticker.Stop()
		minutes := 0
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				minutes++
				if err := u.tg.SendMessage(chatID, i18n.T(lang, "video.still_generating", minutes)); err != nil {
					log.Printf("send video keep-alive to chat %d: %v", chatID, err)
				}
			}
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { close(done) }) }
}

// sendVideoPromptReview shows the current LLM-generated motion (or negative)
// prompt with Keep / Modify buttons.
func (u *BotUseCase) sendVideoPromptReview(chatID int64, state *imageToVideoWizardState, negative bool) error {
	keepCB, modCB, titleKey, prompt := cbVidMotionKeep, cbVidMotionModify, "video.prompt.motion_review", state.prompt
	state.stage = imageToVideoWizardStageReviewMotion
	if negative {
		keepCB, modCB, titleKey, prompt = cbVidNegKeep, cbVidNegModify, "video.prompt.negative_review", state.negativePrompt
		state.stage = imageToVideoWizardStageReviewNegative
		if strings.TrimSpace(prompt) == "" {
			prompt = "-"
		}
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(state.lang, titleKey, prompt), [][]ports.InlineButton{
		{{Text: i18n.T(state.lang, "button.video_prompt_keep"), CallbackData: keepCB}},
		{{Text: i18n.T(state.lang, "button.video_prompt_modify"), CallbackData: modCB}},
	})
}

// handleVideoPromptDecision handles the Keep / Modify buttons shown under
// the motion and negative prompts.
func (u *BotUseCase) handleVideoPromptDecision(ctx context.Context, chatID int64, action string) error {
	state, ok := u.getImageToVideoWizard(chatID)
	if !ok {
		return nil
	}
	switch action {
	case cbVidMotionKeep:
		if state.stage != imageToVideoWizardStageReviewMotion {
			return nil
		}
		return u.sendVideoPromptReview(chatID, state, true)
	case cbVidMotionModify:
		if state.stage != imageToVideoWizardStageReviewMotion {
			return nil
		}
		state.stage = imageToVideoWizardStageAwaitingMotionInstructions
		return u.tg.SendMessage(chatID, i18n.T(state.lang, "video.prompt.ask_motion_instructions"))
	case cbVidNegModify:
		if state.stage != imageToVideoWizardStageReviewNegative {
			return nil
		}
		state.stage = imageToVideoWizardStageAwaitingNegativeInstructions
		return u.tg.SendMessage(chatID, i18n.T(state.lang, "video.prompt.ask_negative_instructions"))
	case cbVidNegKeep:
		if state.stage != imageToVideoWizardStageReviewNegative {
			return nil
		}
		u.clearImageToVideoWizard(chatID)
		return u.startAutoVideoGeneration(ctx, chatID, state)
	}
	return nil
}

// refineVideoPrompt rewrites the motion or negative prompt under review
// using the user's custom description, then shows it for review again.
func (u *BotUseCase) refineVideoPrompt(ctx context.Context, chatID int64, state *imageToVideoWizardState, instructions string) error {
	negative := state.stage == imageToVideoWizardStageAwaitingNegativeInstructions
	if instructions == "" {
		return u.tg.SendMessage(chatID, i18n.T(state.lang, "video.prompt.ask_motion_instructions"))
	}
	current, kind, systemPrompt := state.prompt, "motion prompt", ports.MotionPromptRefineSystemPrompt
	if negative {
		current, kind, systemPrompt = state.negativePrompt, "negative prompt", ports.NegativePromptRefineSystemPrompt
	}
	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "video.prompt.refining")); err != nil {
		return err
	}
	// ExplainModeration is the LLMProvider's generic system+user text
	// completion; it is reused here to rewrite a single prompt.
	out, err := u.llm.ExplainModeration(ctx, ports.ModerationExplanationRequest{
		SystemPrompt: systemPrompt,
		UserPrompt:   fmt.Sprintf("Current %s:\n%s\n\nUser's custom description:\n%s", kind, strings.TrimSpace(current), instructions),
	})
	out = strings.Trim(strings.TrimSpace(out), "\"`")
	if err != nil || out == "" {
		log.Printf("refine %s failed (chat %d): %v", kind, chatID, err)
		if sendErr := u.tg.SendMessage(chatID, i18n.T(state.lang, "video.prompt.refine_failed")); sendErr != nil {
			return sendErr
		}
		return u.sendVideoPromptReview(chatID, state, negative)
	}
	if negative {
		state.negativePrompt = out
	} else {
		state.prompt = out
	}
	return u.sendVideoPromptReview(chatID, state, negative)
}

// startAutoVideoGeneration kicks off video generation once the user has
// confirmed both prompts of the "AI prompts" flow.
func (u *BotUseCase) startAutoVideoGeneration(ctx context.Context, chatID int64, state *imageToVideoWizardState) error {
	if ok, err := u.ensureCredit(ctx, chatID, state.lang, state.userID, estimateVideoCostUSD(state.provider.Name(), state.durationSeconds)); err != nil || !ok {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "video.generating", u.providerDisplayName(state.provider.Name()))+"\n"+estCostLine(state.lang, estimateVideoCostUSD(state.provider.Name(), state.durationSeconds))); err != nil {
		return err
	}
	// The AI-prompts flow already generated a motion-only prompt for this
	// still, so there is nothing to upgrade here.
	u.runAsync(func() {
		u.finishImageToVideoWizardAsync(ctx, chatID, state, state.provider, state.img, state.imageURL)
	})
	return nil
}
