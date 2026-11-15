package application

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// ErrBulkPlanNotFound is returned when a bulk plan job doesn't exist (or
// belongs to someone else, which is reported the same way).
var ErrBulkPlanNotFound = errors.New("bulk plan not found")

// webCreativeState holds the WebUseCase fields for the creative features;
// it is embedded in WebUseCase.
type webCreativeState struct {
	linkPreviewer ports.LinkPreviewer
	bulkOnce      sync.Once
	bulkPlanner   *bulkPlanner
	webContentPlanState
}

// SetLinkPreviewer enables fetching page metadata for URLs sent to the
// newsjack endpoint. Optional.
func (w *WebUseCase) SetLinkPreviewer(p ports.LinkPreviewer) { w.linkPreviewer = p }

func (w *WebUseCase) bulk() *bulkPlanner {
	w.bulkOnce.Do(func() {
		w.bulkPlanner = newBulkPlanner(w.postDrafts, w.generatedImages, w.imageStore, w.jobs, w.usage, w.accounts)
	})
	return w.bulkPlanner
}

// GenerateNewsjackIdeas bridges a trending URL/tweet/headline to the
// client's niche, returning 3 variations (same shape as GeneratePostIdeas).
func (w *WebUseCase) GenerateNewsjackIdeas(ctx context.Context, userID, clientID int64, trendInput, lang, model string) ([3]ports.PostVariation, error) {
	v, _, err := w.GenerateNewsjackIdeasSession(ctx, userID, clientID, trendInput, lang, model)
	return v, err
}

// GenerateNewsjackIdeasSession is GenerateNewsjackIdeas that also persists
// the generation as a content session and returns its ID (0 when
// persistence is unavailable or failed).
func (w *WebUseCase) GenerateNewsjackIdeasSession(ctx context.Context, userID, clientID int64, trendInput, lang, model string) ([3]ports.PostVariation, int64, error) {
	var zero [3]ports.PostVariation
	if strings.TrimSpace(trendInput) == "" {
		return zero, 0, fmt.Errorf("%w: trend_input is required", ErrInvalidInput)
	}
	client, err := w.loadOwnedClient(ctx, userID, clientID)
	if err != nil {
		return zero, 0, err
	}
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
	ideas, err := llm.GenerateNewsjackIdeas(ctx, buildNewsjackClientPrompt(*client), enrichTrendInput(ctx, w.linkPreviewer, trendInput), lang)
	if err != nil {
		return zero, 0, fmt.Errorf("generate newsjack ideas: %w", err)
	}
	recordTextUsage(ctx, w.usage, userID, llmName, ideas.CostUSD)
	if ideas.CostUSD != nil {
		share := *ideas.CostUSD / float64(len(ideas.Variations))
		for i := range ideas.Variations {
			c := share
			ideas.Variations[i].CostUSD = &c
		}
	}
	sessionID := w.saveContentSession(ctx, domain.ContentSessionKindNewsjack, userID, *client, strings.TrimSpace(trendInput), lang, buildNewsjackClientPrompt(*client), ideas.Variations)
	return ideas.Variations, sessionID, nil
}

// RoastDraft critiques a draft (text and/or image) from the perspective of
// the client's target audience. lang is the language the critique is
// written in (defaults to the client's content language). The critique and
// the draft input are persisted as a kind="roast" content session; the
// returned session ID is 0 when persistence is unavailable or failed.
func (w *WebUseCase) RoastDraft(ctx context.Context, userID, clientID int64, draftText string, image []byte, lang, model string) (*ports.DraftCritique, int64, error) {
	draftText = strings.TrimSpace(draftText)
	if draftText == "" && len(image) == 0 {
		return nil, 0, fmt.Errorf("%w: draft_text or image is required", ErrInvalidInput)
	}
	if len(image) > maxDraftImageBytes {
		return nil, 0, fmt.Errorf("%w: image exceeds 10 MB", ErrInvalidInput)
	}
	client, err := w.loadOwnedClient(ctx, userID, clientID)
	if err != nil {
		return nil, 0, err
	}
	lang = strings.TrimSpace(lang)
	if lang == "" {
		lang = client.Language
	}
	if lang == "" {
		lang = string(i18n.Default)
	}
	llm, llmName, err := w.resolveLLM(model)
	if err != nil {
		return nil, 0, err
	}
	if err := requireCredit(ctx, w.accounts, userID, w.textCostEstimate(ctx, llmName)); err != nil {
		return nil, 0, err
	}
	draftText = truncateRunes(draftText, maxDraftTextRunes)
	critique, err := llm.CritiqueDraft(ctx, buildClientProfile(*client), draftText, image, lang)
	if err != nil {
		return nil, 0, fmt.Errorf("critique draft: %w", err)
	}
	recordTextUsage(ctx, w.usage, userID, llmName, critique.CostUSD)
	sessionID := w.saveRoastSession(ctx, userID, *client, draftText, image, lang, critique)
	return critique, sessionID, nil
}

// maxRoastImageDataURLBytes caps the size of a draft image stored inline in
// a roast session's metadata as a base64 data URL. Larger images are only
// flagged as attached so a multi-megabyte payload never bloats the JSONB
// column; the critique itself always survives a reload.
const maxRoastImageDataURLBytes = 256 << 10

// saveRoastSession persists a "Roast My Draft" critique and its input as a
// kind="roast" content session, returning the session ID (0 when persistence
// is disabled or failed). Best effort: the critique is returned to the user
// regardless.
func (w *WebUseCase) saveRoastSession(ctx context.Context, userID int64, client domain.Client, draftText string, image []byte, lang string, critique *ports.DraftCritique) int64 {
	metadata := map[string]any{
		"critique":   critique.Text,
		"draft_text": draftText,
	}
	if critique.CostUSD != nil {
		metadata["cost_usd"] = *critique.CostUSD
	}
	if len(image) > 0 {
		if len(image) <= maxRoastImageDataURLBytes {
			metadata["image_data_url"] = "data:" + http.DetectContentType(image) + ";base64," + base64.StdEncoding.EncodeToString(image)
		} else {
			metadata["image_attached"] = true
			metadata["image_bytes"] = len(image)
		}
	}
	return w.saveContentSessionWithMetadata(ctx, domain.ContentSessionKindRoast, userID, client, draftText, lang, buildClientProfile(client), [3]ports.PostVariation{}, metadata)
}

// BulkPlanInput is the web request for a One-Click Month.
type BulkPlanInput struct {
	ClientID int64
	Theme    string
	Language string
	Count    int
	Model    string
	// MediaType is text, image or video (empty = image).
	MediaType string
	// ChatID is the Telegram chat notified when each post publishes.
	ChatID int64
}

// StartBulkPlan validates the request, reserves credit for the whole plan
// and starts it in the background, returning the job to poll.
func (w *WebUseCase) StartBulkPlan(ctx context.Context, userID int64, in BulkPlanInput) (*BulkPlanJob, error) {
	count, err := normalizeBulkCount(in.Count)
	if err != nil {
		return nil, err
	}
	client, err := w.loadOwnedClient(ctx, userID, in.ClientID)
	if err != nil {
		return nil, err
	}
	llm, llmName, err := w.resolveLLM(in.Model)
	if err != nil {
		return nil, err
	}
	mediaType, err := normalizeBulkMediaType(in.MediaType)
	if err != nil {
		return nil, err
	}
	var provider ports.ImageProvider
	imageEstimate := 0.0
	var video *bulkVideoGen
	if mediaType != BulkMediaText {
		provider = defaultImageProvider(w.imageProviders)
		if provider != nil {
			imageEstimate = domain.ApplyMarkup(estimateImageCostUSD(provider.Name()), w.markups(ctx)[markupKey(domain.UsageKindImage, provider.Name())])
		}
	}
	videoEstimate := 0.0
	if mediaType == BulkMediaVideo {
		vp := w.videoProviders[ports.VideoProviderWan25]
		if vp == nil || provider == nil {
			return nil, fmt.Errorf("video plans need an image and a video provider configured")
		}
		videoEstimate = domain.ApplyMarkup(estimateVideoCostUSD(vp.Name(), 0), w.markups(ctx)[markupKey(domain.UsageKindVideo, vp.Name())])
		video = &bulkVideoGen{provider: vp, estimate: videoEstimate, duration: ports.MinVideoDurationSeconds,
			repo: w.generatedVideos, store: w.videoStore, publicURL: w.resolvePublicImageURL}
	}
	estimate := bulkPlanEstimateUSD(count, w.textCostEstimate(ctx, llmName), imageEstimate+videoEstimate)
	if err := requireCredit(ctx, w.accounts, userID, estimate); err != nil {
		return nil, err
	}
	timezone := ""
	if w.accounts != nil {
		if acct, err := w.accounts.Get(ctx, userID); err == nil {
			timezone = acct.Timezone
		}
	}
	imageLang := strings.TrimSpace(in.Language)
	if imageLang == "" {
		imageLang = client.Language
	}
	return w.bulk().start(bulkPlanRequest{
		userID:        userID,
		clientID:      client.ID,
		chatID:        in.ChatID,
		client:        *client,
		theme:         truncateRunes(strings.TrimSpace(in.Theme), 500),
		lang:          client.Language,
		imageLang:     imageLang,
		count:         count,
		llm:           llm,
		llmName:       llmName,
		imageProvider: provider,
		imageEstimate: imageEstimate,
		mediaType:     mediaType,
		video:         video,
		timezone:      timezone,
	})
}

// GetBulkPlan returns the progress of one of the user's bulk plans.
func (w *WebUseCase) GetBulkPlan(_ context.Context, userID int64, jobID string) (*BulkPlanJob, error) {
	job, ok := w.bulk().get(jobID, userID)
	if !ok {
		return nil, ErrBulkPlanNotFound
	}
	return job, nil
}

// SettingsOption is a selectable value of a user setting.
type SettingsOption struct {
	Value string
	Label string
}

// SettingsOptions lists the selectable timezones and UI languages.
func (w *WebUseCase) SettingsOptions() (timezones, languages []SettingsOption) {
	timezones = make([]SettingsOption, 0, len(domain.Timezones)+1)
	hasUTC := false
	for _, tz := range domain.Timezones {
		timezones = append(timezones, SettingsOption{Value: tz.Name, Label: tz.Label})
		if tz.Name == "UTC" {
			hasUTC = true
		}
	}
	if !hasUTC {
		timezones = append(timezones, SettingsOption{Value: "UTC", Label: "🌐 UTC"})
	}
	languages = make([]SettingsOption, 0, len(i18n.Supported))
	for _, l := range i18n.Supported {
		languages = append(languages, SettingsOption{Value: string(l), Label: i18n.DisplayName(l)})
	}
	return timezones, languages
}

// UpdateSettings changes the user's timezone and/or preferred language
// (nil leaves a setting unchanged) and returns the updated profile.
func (w *WebUseCase) UpdateSettings(ctx context.Context, userID int64, timezone, language *string) (*Profile, error) {
	if timezone != nil {
		tz := strings.TrimSpace(*timezone)
		if tz == "" || strings.EqualFold(tz, "local") {
			return nil, fmt.Errorf("%w: invalid timezone", ErrInvalidInput)
		}
		if _, err := time.LoadLocation(tz); err != nil {
			return nil, fmt.Errorf("%w: unknown timezone %q", ErrInvalidInput, tz)
		}
		if w.accounts == nil {
			return nil, fmt.Errorf("timezone settings not configured")
		}
		if err := w.accounts.SetTimezone(ctx, userID, tz); err != nil {
			return nil, fmt.Errorf("set timezone: %w", err)
		}
	}
	if language != nil {
		code := strings.ToLower(strings.TrimSpace(*language))
		if !i18n.IsSupported(code) {
			return nil, fmt.Errorf("%w: unsupported language %q", ErrInvalidInput, code)
		}
		if err := w.users.UpdateLanguage(ctx, userID, code); err != nil {
			return nil, fmt.Errorf("set language: %w", err)
		}
	}
	return w.GetProfile(ctx, userID)
}
