package application

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

type standaloneVideoWizardStage int

const (
	standaloneVideoWizardStageAwaitingMedia standaloneVideoWizardStage = iota
	standaloneVideoWizardStageAwaitingPrompt
	standaloneVideoWizardStageAwaitingNegativePrompt
)

type standaloneVideoWizardState struct {
	clientID       int64
	userID         int64
	lang           i18n.Language
	stage          standaloneVideoWizardStage
	sourceImage    string
	prompt         string
	negativePrompt string
}

type imageToVideoWizardStage int

const (
	imageToVideoWizardStageAwaitingPrompt imageToVideoWizardStage = iota
	imageToVideoWizardStageAwaitingNegativePrompt
)

type imageToVideoWizardState struct {
	imageID        int64
	userID         int64
	lang           i18n.Language
	stage          imageToVideoWizardStage
	prompt         string
	negativePrompt string
}

type postMediaUploadWizardState struct {
	clientID       int64
	userID         int64
	lang           i18n.Language
	variationIndex int
}

func (u *BotUseCase) startStandaloneVideoWizard(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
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
	provider, err := u.defaultVideoProvider()
	if err != nil {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "video.generating", providerDisplayName(provider.Name()))); err != nil {
		return err
	}
	imageURL, err := u.resolvePublicImageURL(ctx, domain.GeneratedImage{
		ClientID: state.clientID,
		FilePath: state.sourceImage,
	})
	if err != nil {
		return err
	}
	asset, err := provider.GenerateVideo(ctx, ports.VideoGenerationRequest{
		Prompt:         state.prompt,
		NegativePrompt: state.negativePrompt,
		ImageURL:       imageURL,
		Lang:           string(state.lang),
	})
	if err != nil {
		if handledErr := u.handleModerationGenerationError(ctx, chatID, state.lang, state.prompt, err); handledErr == nil {
			return nil
		}
		return errors.Join(fmt.Errorf("generate standalone video: %w", err), u.tg.SendMessage(chatID, i18n.T(state.lang, "video.generation_failed")))
	}
	absPath, err := u.videoStore.Save(asset.Data, asset.Extension)
	if err != nil {
		return fmt.Errorf("save generated video to disk: %w", err)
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
		return fmt.Errorf("persist generated standalone video: %w", err)
	}
	caption := i18n.T(state.lang, "video.generated_caption", providerDisplayName(provider.Name()))
	rows := [][]ports.InlineButton{
		{
			{Text: i18n.T(state.lang, "button.keep_video"), CallbackData: fmt.Sprintf("%s:%d", cbVidKeep, record.ID)},
			{Text: i18n.T(state.lang, "button.discard_video"), CallbackData: fmt.Sprintf("%s:%d", cbVidDiscard, record.ID)},
		},
	}
	return u.tg.SendVideoWithInlineKeyboard(chatID, asset.Data, filepath.Base(absPath), caption, rows)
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

func (u *BotUseCase) defaultVideoProvider() (ports.VideoProvider, error) {
	if len(u.videoProviders) == 0 {
		return nil, fmt.Errorf("no video providers configured")
	}
	names := make([]string, 0, len(u.videoProviders))
	for name := range u.videoProviders {
		names = append(names, name)
	}
	sort.Strings(names)
	return u.videoProviders[names[0]], nil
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

func (u *BotUseCase) startImageToVideoWizard(ctx context.Context, chatID int64, imageID int64, tgUser TelegramUser) error {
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
		u.clearImageToVideoWizard(chatID)
		return true, u.finishImageToVideoWizard(ctx, chatID, state)
	default:
		return true, nil
	}
}

func (u *BotUseCase) finishImageToVideoWizard(ctx context.Context, chatID int64, state *imageToVideoWizardState) error {
	provider, err := u.defaultVideoProvider()
	if err != nil {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "video.generating", providerDisplayName(provider.Name()))); err != nil {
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
		return errors.Join(fmt.Errorf("resolve public image url: %w", err), u.tg.SendMessage(chatID, i18n.T(state.lang, "video.generation_failed")))
	}

	asset, err := provider.GenerateVideo(ctx, ports.VideoGenerationRequest{
		Prompt:         state.prompt,
		NegativePrompt: state.negativePrompt,
		ImageURL:       imageURL,
		Lang:           string(state.lang),
	})
	if err != nil {
		if handledErr := u.handleModerationGenerationError(ctx, chatID, state.lang, state.prompt, err); handledErr == nil {
			return nil
		}
		return errors.Join(fmt.Errorf("generate video: %w", err), u.tg.SendMessage(chatID, i18n.T(state.lang, "video.generation_failed")))
	}

	absPath, err := u.videoStore.Save(asset.Data, asset.Extension)
	if err != nil {
		return fmt.Errorf("save generated video to disk: %w", err)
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
		return fmt.Errorf("persist generated video: %w", err)
	}

	caption := i18n.T(state.lang, "video.generated_caption", providerDisplayName(provider.Name()))
	rows := [][]ports.InlineButton{
		{
			{Text: i18n.T(state.lang, "button.keep_video"), CallbackData: fmt.Sprintf("%s:%d", cbVidKeep, record.ID)},
			{Text: i18n.T(state.lang, "button.discard_video"), CallbackData: fmt.Sprintf("%s:%d", cbVidDiscard, record.ID)},
		},
	}
	return u.tg.SendVideoWithInlineKeyboard(chatID, asset.Data, filepath.Base(absPath), caption, rows)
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
