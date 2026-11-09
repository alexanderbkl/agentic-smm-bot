package application

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// cbPostEdit payload actions: "<draftID>" opens the edit menu; the others
// are "<draftID>:<action>".
const (
	postEditActionText     = "text"
	postEditActionMedia    = "media"
	postEditActionTextOwn  = "text_own"
	postEditActionTextAI   = "text_ai"
	postEditActionMediaOwn = "media_own"
	postEditActionMediaAI  = "media_ai"
	postEditStageOwnText   = "own_text"
	postEditStageAIText    = "ai_text"
	postEditStageOwnMedia  = "own_media"
)

// editPostWizardState tracks a pending text/media change on a saved draft:
// the next message (or photo/video) from the chat is applied to draftID.
type editPostWizardState struct {
	draftID int64
	userID  int64
	lang    i18n.Language
	stage   string
}

func (u *BotUseCase) handlePostEditCallback(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	idStr, action, _ := strings.Cut(payload, ":")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		return fmt.Errorf("parse post id from %q: %w", payload, err)
	}
	draft, lang, err := u.loadOwnedPostDraft(ctx, tgUser, id)
	if err != nil {
		return u.replyPostNotFound(chatID, lang, err)
	}
	if draft.Status == domain.PostDraftStatusPublished {
		return u.tg.SendMessage(chatID, i18n.T(lang, "post_edit.published"))
	}
	btn := func(key, act string) []ports.InlineButton {
		return []ports.InlineButton{{Text: i18n.T(lang, key), CallbackData: fmt.Sprintf("%s:%d:%s", cbPostEdit, id, act)}}
	}

	switch action {
	case "":
		return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "post_edit.menu"), [][]ports.InlineButton{
			btn("button.edit_post_text", postEditActionText),
			btn("button.edit_post_media", postEditActionMedia),
		})
	case postEditActionText:
		return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "post_edit.text_menu"), [][]ports.InlineButton{
			btn("button.edit_text_own", postEditActionTextOwn),
			btn("button.edit_text_ai", postEditActionTextAI),
		})
	case postEditActionMedia:
		return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "post_edit.media_menu"), [][]ports.InlineButton{
			btn("button.edit_media_own", postEditActionMediaOwn),
			btn("button.edit_media_ai", postEditActionMediaAI),
		})
	case postEditActionTextOwn:
		u.setEditPostWizard(chatID, &editPostWizardState{draftID: id, userID: draft.UserID, lang: lang, stage: postEditStageOwnText})
		return u.tg.SendMessage(chatID, i18n.T(lang, "post_edit.ask_text"))
	case postEditActionTextAI:
		u.setEditPostWizard(chatID, &editPostWizardState{draftID: id, userID: draft.UserID, lang: lang, stage: postEditStageAIText})
		return u.tg.SendMessage(chatID, i18n.T(lang, "post_edit.ask_ai_instructions"))
	case postEditActionMediaOwn:
		if u.imageStore == nil || u.videoStore == nil {
			return u.tg.SendMessage(chatID, i18n.T(lang, "post_edit.media_failed"))
		}
		u.setEditPostWizard(chatID, &editPostWizardState{draftID: id, userID: draft.UserID, lang: lang, stage: postEditStageOwnMedia})
		return u.tg.SendMessage(chatID, i18n.T(lang, "post_edit.ask_media"))
	case postEditActionMediaAI:
		return u.regeneratePostDraftMedia(ctx, chatID, lang, draft)
	}
	return fmt.Errorf("unknown post edit action: %q", payload)
}

func (u *BotUseCase) handleEditPostWizardText(ctx context.Context, chatID int64, text string) (bool, error) {
	state, ok := u.getEditPostWizard(chatID)
	if !ok {
		return false, nil
	}
	trimmed := strings.TrimSpace(text)
	if strings.EqualFold(trimmed, "/cancel") {
		u.clearEditPostWizard(chatID)
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.cancelled"))
	}
	if state.stage == postEditStageOwnMedia {
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "post_edit.awaiting_media"))
	}
	if trimmed == "" {
		return true, nil
	}
	u.clearEditPostWizard(chatID)

	draft, err := u.postDrafts.FindByID(ctx, state.draftID)
	if err != nil {
		return true, u.replyPostNotFound(chatID, state.lang, err)
	}
	if draft.Status == domain.PostDraftStatusPublished {
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "post_edit.published"))
	}

	if state.stage == postEditStageOwnText {
		// Platform variants would otherwise keep showing the old copy.
		if err := u.postDrafts.UpdateContent(ctx, draft.ID, trimmed, "", "", "", draft.Hashtags); err != nil {
			return true, fmt.Errorf("update post draft text: %w", err)
		}
		return true, u.finishPostEdit(ctx, chatID, state.lang, draft.ID)
	}
	return true, u.applyAIPostTextEdit(ctx, chatID, state, draft, trimmed)
}

func (u *BotUseCase) applyAIPostTextEdit(ctx context.Context, chatID int64, state *editPostWizardState, draft *domain.PostDraft, instructions string) error {
	llmName := ""
	if draft.LLMProvider != nil {
		llmName = *draft.LLMProvider
	}
	est := estimateTextCostUSD(llmName)
	if ok, err := u.ensureCredit(ctx, chatID, state.lang, state.userID, est); err != nil || !ok {
		return err
	}
	client, err := u.clients.FindByID(ctx, draft.ClientID)
	if err != nil {
		return fmt.Errorf("load client for post edit: %w", err)
	}
	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "post_modify.modifying")+"\n"+estCostLine(state.lang, est)); err != nil {
		return err
	}
	original := ports.PostVariation{
		Caption: draft.Caption, CaptionInstagram: draft.CaptionInstagram, CaptionTikTok: draft.CaptionTikTok,
		CaptionLinkedIn: draft.CaptionLinkedIn, Hashtags: strings.Fields(draft.Hashtags), ImagePrompt: draft.ImagePrompt,
	}
	updated, err := u.llmByName(llmName).ModifyPostIdea(ctx, buildClientSystemPrompt(*client), serializePostVariation(original), instructions)
	if err != nil {
		return errors.Join(fmt.Errorf("modify post draft text: %w", err), u.tg.SendMessage(chatID, i18n.T(state.lang, "post_modify.failed")))
	}
	u.recordTextUsage(ctx, state.userID, llmName, updated.CostUSD)
	if err := u.postDrafts.UpdateContent(ctx, draft.ID, updated.Caption, updated.CaptionInstagram, updated.CaptionTikTok, updated.CaptionLinkedIn, strings.Join(updated.Hashtags, " ")); err != nil {
		return fmt.Errorf("update post draft text: %w", err)
	}
	return u.finishPostEdit(ctx, chatID, state.lang, draft.ID)
}

// handleEditPostWizardMedia replaces the draft's attached media with the
// uploaded photo or video, if an edit-media wizard is active.
func (u *BotUseCase) handleEditPostWizardMedia(ctx context.Context, chatID int64, fileID string, isVideo bool) (bool, error) {
	state, ok := u.getEditPostWizard(chatID)
	if !ok || state.stage != postEditStageOwnMedia {
		return false, nil
	}
	draft, err := u.postDrafts.FindByID(ctx, state.draftID)
	if err != nil {
		u.clearEditPostWizard(chatID)
		return true, u.replyPostNotFound(chatID, state.lang, err)
	}
	if draft.Status == domain.PostDraftStatusPublished {
		u.clearEditPostWizard(chatID)
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "post_edit.published"))
	}
	data, err := u.tg.DownloadFile(fileID)
	if err != nil {
		return true, fmt.Errorf("download post edit media: %w", err)
	}
	var path string
	if isVideo {
		path, err = u.videoStore.Save(data, ".mp4")
	} else {
		path, err = u.imageStore.Save(data, ".jpg")
	}
	if err != nil {
		return true, fmt.Errorf("save post edit media: %w", err)
	}
	if err := u.deletePostDraftAssets(ctx, draft.ID); err != nil {
		return true, err
	}
	id := draft.ID
	if isVideo {
		err = u.generatedVideos.Create(ctx, &domain.GeneratedVideo{
			ClientID: draft.ClientID, UserID: draft.UserID, PostDraftID: &id,
			Provider: ports.MediaProviderUserUpload, Prompt: draft.ImagePrompt, FilePath: path, Status: domain.VideoStatusSaved,
		})
	} else {
		err = u.generatedImages.Create(ctx, &domain.GeneratedImage{
			ClientID: draft.ClientID, UserID: draft.UserID, PostDraftID: &id,
			Provider: ports.MediaProviderUserUpload, Prompt: draft.ImagePrompt, FilePath: path, Status: domain.ImageStatusSaved,
		})
	}
	if err != nil {
		return true, fmt.Errorf("persist post edit media: %w", err)
	}
	u.clearEditPostWizard(chatID)
	return true, u.finishPostEdit(ctx, chatID, state.lang, draft.ID)
}

// regeneratePostDraftMedia generates a new image from the draft's image
// prompt and swaps it in for any media already attached.
func (u *BotUseCase) regeneratePostDraftMedia(ctx context.Context, chatID int64, lang i18n.Language, draft *domain.PostDraft) error {
	provider := defaultImageProvider(u.imageProviders)
	if provider == nil || u.imageStore == nil {
		return u.tg.SendMessage(chatID, i18n.T(lang, "post_edit.media_failed"))
	}
	if ok, err := u.ensureCredit(ctx, chatID, lang, draft.UserID, estimateImageCostUSD(provider.Name())); err != nil || !ok {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(lang, "image.generating", u.providerDisplayName(provider.Name()))+"\n"+estCostLine(lang, estimateImageCostUSD(provider.Name()))); err != nil {
		return err
	}
	prompt := draft.ImagePrompt
	if strings.TrimSpace(prompt) == "" {
		prompt = draft.Caption
	}
	d := *draft
	u.runAsync(func() {
		asset, err := provider.GenerateImage(ctx, ports.ImageGenerationRequest{Prompt: prompt, Lang: string(lang)})
		if err != nil {
			_ = u.tg.SendMessage(chatID, i18n.T(lang, "image.generation_failed"))
			return
		}
		path, err := u.imageStore.Save(asset.Data, asset.Extension)
		if err != nil {
			_ = u.tg.SendMessage(chatID, i18n.T(lang, "image.generation_failed"))
			return
		}
		if err := u.deletePostDraftAssets(ctx, d.ID); err != nil {
			_ = u.tg.SendMessage(chatID, i18n.T(lang, "post_edit.media_failed"))
			return
		}
		id := d.ID
		if err := u.generatedImages.Create(ctx, &domain.GeneratedImage{
			ClientID: d.ClientID, UserID: d.UserID, PostDraftID: &id, Provider: provider.Name(),
			Prompt: prompt, FilePath: path, CostUSD: asset.CostUSD, Status: domain.ImageStatusSaved,
		}); err != nil {
			_ = u.tg.SendMessage(chatID, i18n.T(lang, "post_edit.media_failed"))
			return
		}
		_ = u.finishPostEdit(ctx, chatID, lang, d.ID)
	})
	return nil
}

// finishPostEdit confirms the change and re-renders the updated post.
func (u *BotUseCase) finishPostEdit(ctx context.Context, chatID int64, lang i18n.Language, draftID int64) error {
	if err := u.tg.SendMessage(chatID, i18n.T(lang, "post_edit.done")); err != nil {
		return err
	}
	draft, err := u.postDrafts.FindByID(ctx, draftID)
	if err != nil {
		return u.replyPostNotFound(chatID, lang, err)
	}
	linkedin := false
	if client, err := u.clients.FindByID(ctx, draft.ClientID); err == nil {
		linkedin = client.HasLinkedInCredentials()
	}
	return u.sendPostDraftWithMedia(ctx, chatID, lang, *draft, linkedin)
}

func (u *BotUseCase) setEditPostWizard(chatID int64, state *editPostWizardState) {
	u.editPostWizardsMu.Lock()
	defer u.editPostWizardsMu.Unlock()
	u.editPostWizards[chatID] = state
}

func (u *BotUseCase) getEditPostWizard(chatID int64) (*editPostWizardState, bool) {
	u.editPostWizardsMu.Lock()
	defer u.editPostWizardsMu.Unlock()
	state, ok := u.editPostWizards[chatID]
	return state, ok
}

func (u *BotUseCase) clearEditPostWizard(chatID int64) {
	u.editPostWizardsMu.Lock()
	defer u.editPostWizardsMu.Unlock()
	delete(u.editPostWizards, chatID)
}
