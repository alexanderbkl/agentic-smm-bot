package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/imagestore"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// DraftTextInput is the editable copy of a saved post draft.
type DraftTextInput struct {
	Caption          string
	CaptionInstagram string
	CaptionTikTok    string
	CaptionLinkedIn  string
	Hashtags         []string
}

// UpdateDraftText overwrites a draft's captions and hashtags, mirroring the
// bot's "edit text / write my own" action. Published drafts are immutable.
func (w *WebUseCase) UpdateDraftText(ctx context.Context, userID, draftID int64, in DraftTextInput) (*domain.PostDraft, error) {
	draft, err := w.loadOwnedDraft(ctx, userID, draftID)
	if err != nil {
		return nil, err
	}
	if draft.Status == domain.PostDraftStatusPublished {
		return nil, ErrPostAlreadyPublished
	}
	caption := strings.TrimSpace(in.Caption)
	if caption == "" && strings.TrimSpace(in.CaptionInstagram) == "" &&
		strings.TrimSpace(in.CaptionTikTok) == "" && strings.TrimSpace(in.CaptionLinkedIn) == "" {
		return nil, fmt.Errorf("%w: caption is required", ErrInvalidInput)
	}
	if err := w.postDrafts.UpdateContent(ctx, draft.ID, caption, strings.TrimSpace(in.CaptionInstagram),
		strings.TrimSpace(in.CaptionTikTok), strings.TrimSpace(in.CaptionLinkedIn), strings.Join(in.Hashtags, " ")); err != nil {
		return nil, fmt.Errorf("update post draft text: %w", err)
	}
	return w.postDrafts.FindByID(ctx, draft.ID)
}

// RewriteDraftText applies free-text instructions to a saved draft with the
// client's configured LLM, mirroring the bot's "✏️ Rewrite with AI" action.
func (w *WebUseCase) RewriteDraftText(ctx context.Context, userID, draftID int64, instructions, model string) (*domain.PostDraft, error) {
	instructions = strings.TrimSpace(instructions)
	if instructions == "" {
		return nil, fmt.Errorf("%w: instructions are required", ErrInvalidInput)
	}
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

	llm, llmName, err := w.resolvePostDraftLLM(draft, model)
	if err != nil {
		return nil, err
	}
	if err := requireCredit(ctx, w.accounts, userID, w.textCostEstimate(ctx, llmName)); err != nil {
		return nil, err
	}
	original := ports.PostVariation{
		Caption: draft.Caption, CaptionInstagram: draft.CaptionInstagram, CaptionTikTok: draft.CaptionTikTok,
		CaptionLinkedIn: draft.CaptionLinkedIn, Hashtags: strings.Fields(draft.Hashtags), ImagePrompt: draft.ImagePrompt,
	}
	updated, err := llm.ModifyPostIdea(ctx, buildClientSystemPrompt(*client), serializePostVariation(original), instructions)
	if err != nil {
		return nil, fmt.Errorf("modify post draft text: %w", err)
	}
	recordTextUsage(ctx, w.usage, userID, llmName, updated.CostUSD)
	if err := w.postDrafts.UpdateContent(ctx, draft.ID, updated.Caption, updated.CaptionInstagram,
		updated.CaptionTikTok, updated.CaptionLinkedIn, strings.Join(updated.Hashtags, " ")); err != nil {
		return nil, fmt.Errorf("update post draft text: %w", err)
	}
	return w.postDrafts.FindByID(ctx, draft.ID)
}

// resolvePostDraftLLM uses the requested model, or the draft's original text
// provider when none is given (bot behaviour), falling back to the default.
func (w *WebUseCase) resolvePostDraftLLM(draft *domain.PostDraft, model string) (ports.LLMProvider, string, error) {
	if strings.TrimSpace(model) != "" {
		return w.resolveLLM(model)
	}
	if draft.LLMProvider != nil && strings.TrimSpace(*draft.LLMProvider) != "" {
		if llm, ok := w.llms[*draft.LLMProvider]; ok && llm != nil {
			return llm, *draft.LLMProvider, nil
		}
	}
	return w.resolveLLM("")
}

// RegenerateDraftMedia replaces a draft's attached media with a freshly
// generated image from its image prompt, mirroring the bot's "🎨 Regenerate
// media (AI)" action. Returns the placeholder image to poll.
func (w *WebUseCase) RegenerateDraftMedia(ctx context.Context, userID, draftID int64, model string) (*domain.GeneratedImage, error) {
	draft, err := w.loadOwnedDraft(ctx, userID, draftID)
	if err != nil {
		return nil, err
	}
	if draft.Status == domain.PostDraftStatusPublished {
		return nil, ErrPostAlreadyPublished
	}
	provider := w.imageProviders[strings.ToLower(strings.TrimSpace(model))]
	if strings.TrimSpace(model) != "" && provider == nil {
		return nil, fmt.Errorf("%w: unknown image model %q", ErrInvalidInput, model)
	}
	if provider == nil {
		provider = defaultImageProvider(w.imageProviders)
	}
	if provider == nil {
		return nil, fmt.Errorf("no image provider configured")
	}
	if w.imageStore == nil {
		return nil, fmt.Errorf("image storage not configured")
	}
	estimate := domain.ApplyMarkup(estimateImageCostUSD(provider.Name()), w.markups(ctx)[markupKey(domain.UsageKindImage, provider.Name())])
	if err := requireCredit(ctx, w.accounts, userID, estimate); err != nil {
		return nil, err
	}
	prompt := strings.TrimSpace(draft.ImagePrompt)
	if prompt == "" {
		prompt = draft.Caption
	}
	if strings.TrimSpace(prompt) == "" {
		return nil, fmt.Errorf("%w: the draft has no image prompt or caption to generate from", ErrInvalidInput)
	}

	postDraftID := draft.ID
	record := &domain.GeneratedImage{
		ClientID:       draft.ClientID,
		UserID:         userID,
		PostDraftID:    &postDraftID,
		VariationIndex: draft.Variation,
		Provider:       provider.Name(),
		Prompt:         prompt,
		Status:         domain.ImageStatusGenerating,
	}
	if err := w.generatedImages.Create(ctx, record); err != nil {
		return nil, fmt.Errorf("create generated image: %w", err)
	}
	go w.regenerateDraftMediaAsync(context.WithoutCancel(ctx), draft, record.ID, provider, prompt)
	return record, nil
}

func (w *WebUseCase) regenerateDraftMediaAsync(ctx context.Context, draft *domain.PostDraft, imageID int64, provider ports.ImageProvider, prompt string) {
	asset, err := provider.GenerateImage(ctx, ports.ImageGenerationRequest{Prompt: prompt, Lang: ""})
	if err != nil {
		_ = w.generatedImages.UpdateResult(ctx, imageID, "", nil, domain.ImageStatusFailed)
		return
	}
	path, err := w.imageStore.Save(asset.Data, asset.Extension)
	if err != nil {
		_ = w.generatedImages.UpdateResult(ctx, imageID, "", nil, domain.ImageStatusFailed)
		return
	}
	w.deleteDraftAssetsExcept(ctx, draft.ID, imageID)
	if err := w.generatedImages.UpdateResult(ctx, imageID, path, asset.CostUSD, domain.ImageStatusSaved); err != nil {
		return
	}
}

// deleteDraftAssetsExcept removes the draft's media rows and files, keeping
// keepImageID (used while replacing media in place).
func (w *WebUseCase) deleteDraftAssetsExcept(ctx context.Context, postDraftID, keepImageID int64) {
	images, err := w.generatedImages.ListByPostDraftID(ctx, postDraftID)
	if err == nil {
		for _, img := range images {
			if img.ID == keepImageID {
				continue
			}
			if err := w.generatedImages.Delete(ctx, img.ID); err == nil && img.FilePath != "" {
				_ = imagestore.Delete(img.FilePath)
			}
		}
	}
	videos, err := w.generatedVideos.ListByPostDraftID(ctx, postDraftID)
	if err == nil {
		for _, vid := range videos {
			if err := w.generatedVideos.Delete(ctx, vid.ID); err == nil && vid.FilePath != "" {
				_ = imagestore.Delete(vid.FilePath)
			}
		}
	}
}

// deleteDraftAssets mirrors BotUseCase.deletePostDraftAssets for web flows.
func (w *WebUseCase) deleteDraftAssets(ctx context.Context, postDraftID int64) error {
	if w.generatedImages != nil {
		images, err := w.generatedImages.ListByPostDraftID(ctx, postDraftID)
		if err != nil {
			return fmt.Errorf("list images for post draft: %w", err)
		}
		for _, img := range images {
			if err := w.generatedImages.Delete(ctx, img.ID); err != nil && !errors.Is(err, domain.ErrGeneratedImageNotFound) {
				return fmt.Errorf("delete generated image: %w", err)
			}
			if img.FilePath != "" {
				_ = imagestore.Delete(img.FilePath)
			}
		}
	}
	if w.generatedVideos != nil {
		videos, err := w.generatedVideos.ListByPostDraftID(ctx, postDraftID)
		if err != nil {
			return fmt.Errorf("list videos for post draft: %w", err)
		}
		for _, vid := range videos {
			if err := w.generatedVideos.Delete(ctx, vid.ID); err != nil && !errors.Is(err, domain.ErrGeneratedVideoNotFound) {
				return fmt.Errorf("delete generated video: %w", err)
			}
			if vid.FilePath != "" {
				_ = imagestore.Delete(vid.FilePath)
			}
		}
	}
	return nil
}
