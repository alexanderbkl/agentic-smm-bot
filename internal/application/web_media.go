package application

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// uploadImageExtensions / uploadVideoExtensions map sniffed content types
// (net/http.DetectContentType) accepted by UploadDraftMedia and EditImage
// to the file extension they are stored with.
var (
	uploadImageExtensions = map[string]string{
		"image/png":  ".png",
		"image/jpeg": ".jpg",
		"image/webp": ".webp",
		"image/gif":  ".gif",
	}
	uploadVideoExtensions = map[string]string{
		"video/mp4":  ".mp4",
		"video/webm": ".webm",
	}
)

func sniffContentType(data []byte) string {
	ct := http.DetectContentType(data)
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	return ct
}

// EditImage is the REST counterpart of the bot's "🖼 Generate from photos"
// (up to ports.MaxEditImages sources) and "✏️ Edit a photo" (1 source)
// wizards: it calls ports.ImageProvider.EditImage in the background with
// the same async/poll contract as GenerateImage, producing a standalone
// image (not yet attached to a post draft).
func (w *WebUseCase) EditImage(ctx context.Context, userID, clientID int64, prompt string, images []ports.ImageInput, lang, model string) (*domain.GeneratedImage, error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil, fmt.Errorf("%w: prompt is required", ErrInvalidInput)
	}
	if len(images) == 0 || len(images) > ports.MaxEditImages {
		return nil, fmt.Errorf("%w: between 1 and %d images are required", ErrInvalidInput, ports.MaxEditImages)
	}
	for i, img := range images {
		ext, ok := uploadImageExtensions[sniffContentType(img.Data)]
		if !ok {
			return nil, fmt.Errorf("%w: image %d must be a PNG, JPEG, WebP or GIF file", ErrInvalidInput, i+1)
		}
		if strings.TrimSpace(img.Filename) == "" {
			images[i].Filename = fmt.Sprintf("image_%d%s", i+1, ext)
		}
	}
	if _, err := w.loadOwnedClient(ctx, userID, clientID); err != nil {
		return nil, err
	}

	// Mirror the bot, which always edits via DALL-E's images/edits endpoint.
	provider := w.imageProviders[ports.ImageProviderDALLE]
	if name := strings.ToLower(strings.TrimSpace(model)); name != "" {
		p, ok := w.imageProviders[name]
		if !ok || p == nil {
			return nil, fmt.Errorf("%w: unknown image model %q", ErrInvalidInput, name)
		}
		provider = p
	}
	if provider == nil {
		provider = defaultImageProvider(w.imageProviders)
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
		VariationIndex: imageVariationIndexStandalone,
		Provider:       provider.Name(),
		Prompt:         prompt,
		Status:         domain.ImageStatusGenerating,
	}
	if err := w.generatedImages.Create(ctx, record); err != nil {
		return nil, fmt.Errorf("create generated image: %w", err)
	}

	go w.editImageAsync(context.WithoutCancel(ctx), record.ID, provider, ports.ImageEditRequest{Prompt: prompt, Lang: lang, Images: images})

	return record, nil
}

func (w *WebUseCase) editImageAsync(ctx context.Context, imageID int64, provider ports.ImageProvider, req ports.ImageEditRequest) {
	asset, err := provider.EditImage(ctx, req)
	if err != nil {
		_ = w.generatedImages.UpdateResult(ctx, imageID, "", nil, domain.ImageStatusFailed)
		return
	}
	absPath, err := w.imageStore.Save(asset.Data, asset.Extension)
	if err != nil {
		_ = w.generatedImages.UpdateResult(ctx, imageID, "", nil, domain.ImageStatusFailed)
		return
	}
	_ = w.generatedImages.UpdateResult(ctx, imageID, absPath, asset.CostUSD, domain.ImageStatusCached)
}

// UploadedMedia is the result of UploadDraftMedia: exactly one of Image or
// Video is set.
type UploadedMedia struct {
	Image *domain.GeneratedImage
	Video *domain.GeneratedVideo
}

// UploadDraftMedia is the REST counterpart of the bot's "📤 Upload media"
// action: it attaches a user-provided image or video file directly to a
// saved post draft (provider ports.MediaProviderUserUpload, status saved),
// so it can be published/scheduled like generated media. Uploads are free.
func (w *WebUseCase) UploadDraftMedia(ctx context.Context, userID, draftID int64, data []byte) (*UploadedMedia, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: file is required", ErrInvalidInput)
	}
	draft, err := w.loadOwnedDraft(ctx, userID, draftID)
	if err != nil {
		return nil, err
	}
	postDraftID := draft.ID
	ct := sniffContentType(data)

	if ext, ok := uploadImageExtensions[ct]; ok {
		absPath, err := w.imageStore.Save(data, ext)
		if err != nil {
			return nil, fmt.Errorf("save uploaded image: %w", err)
		}
		record := &domain.GeneratedImage{
			ClientID:       draft.ClientID,
			UserID:         userID,
			PostDraftID:    &postDraftID,
			VariationIndex: draft.Variation,
			Provider:       ports.MediaProviderUserUpload,
			Prompt:         draft.ImagePrompt,
			FilePath:       absPath,
			Status:         domain.ImageStatusSaved,
		}
		if err := w.generatedImages.Create(ctx, record); err != nil {
			return nil, fmt.Errorf("persist uploaded image: %w", err)
		}
		return &UploadedMedia{Image: record}, nil
	}

	if ext, ok := uploadVideoExtensions[ct]; ok {
		absPath, err := w.videoStore.Save(data, ext)
		if err != nil {
			return nil, fmt.Errorf("save uploaded video: %w", err)
		}
		record := &domain.GeneratedVideo{
			ClientID:       draft.ClientID,
			UserID:         userID,
			PostDraftID:    &postDraftID,
			VariationIndex: draft.Variation,
			Provider:       ports.MediaProviderUserUpload,
			Prompt:         draft.ImagePrompt,
			FilePath:       absPath,
			Status:         domain.VideoStatusSaved,
		}
		if err := w.generatedVideos.Create(ctx, record); err != nil {
			return nil, fmt.Errorf("persist uploaded video: %w", err)
		}
		return &UploadedMedia{Video: record}, nil
	}

	return nil, fmt.Errorf("%w: file must be a PNG, JPEG, WebP or GIF image or an MP4/WebM video", ErrInvalidInput)
}
