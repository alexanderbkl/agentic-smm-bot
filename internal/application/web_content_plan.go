package application

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// Content Plan: the web counterpart of the bot's /plan wizard. Plans live in
// memory (like bulk plans) and are saved as scheduled post drafts, optionally
// with generated or uploaded media.

// ErrContentPlanNotFound is returned when a plan doesn't exist or belongs to
// another user.
var ErrContentPlanNotFound = errors.New("content plan not found")

// Content plan statuses.
const (
	ContentPlanStatusDraft  = "draft"
	ContentPlanStatusSaving = "saving"
	ContentPlanStatusSaved  = "saved"
)

// ContentPlanSlot is one scheduled slot of a content plan.
type ContentPlanSlot struct {
	Index     int
	At        time.Time
	Kind      string
	Generated bool
	Keep      bool
	Variation ports.PostVariation
	// PostDraftID is set once the slot has been saved.
	PostDraftID int64
	ImageID     *int64
	VideoID     *int64
	// Error describes a non-fatal problem with this slot (e.g. its media
	// could not be generated); the draft may still exist.
	Error string

	// imagePath/videoPath are media the user uploaded while editing the
	// slot; when empty, media is generated from the image prompt on save.
	imagePath string
	videoPath string
}

// HasUploadedMedia reports whether the slot has user-uploaded media that
// will be attached on save instead of generating new media.
func (s *ContentPlanSlot) HasUploadedMedia() bool {
	return s.imagePath != "" || s.videoPath != ""
}

// HasUploadedImage reports whether the slot uses a user-uploaded image.
func (s *ContentPlanSlot) HasUploadedImage() bool { return s.imagePath != "" }

// HasUploadedVideo reports whether the slot uses a user-uploaded video.
func (s *ContentPlanSlot) HasUploadedVideo() bool { return s.videoPath != "" }

// ContentPlan is a snapshot of one web content plan.
type ContentPlan struct {
	ID         string
	UserID     int64
	ClientID   int64
	ClientName string
	Days       int
	PerDay     int
	Kind       string
	Theme      string
	MasterPlan string
	Language   string
	Model      string
	Status     string
	Busy       bool
	Slots      []ContentPlanSlot
	CreatedAt  time.Time
	UpdatedAt  time.Time

	uiLang   i18n.Language
	timezone *time.Location

	mu sync.Mutex
}

// ContentPlanInput is the create-plan request.
type ContentPlanInput struct {
	ClientID    int64
	Days        int
	PostsPerDay int
	Kind        string
	Theme       string
	MasterPlan  string
	Language    string
	Model       string
}

// ContentPlanSlotPatch is a partial slot update.
type ContentPlanSlotPatch struct {
	Caption *string
	Kind    *string
	Keep    *bool
}

// ContentPlanSaveResult summarises saving a plan.
type ContentPlanSaveResult struct {
	Plan   *ContentPlan
	Saved  int
	Failed int
}

// webContentPlanState is embedded in WebUseCase (see webCreativeState).
type webContentPlanState struct {
	planMu sync.Mutex
	plans  map[string]*ContentPlan
}

func normalizePlanKind(kind string) (string, error) {
	k := strings.ToLower(strings.TrimSpace(kind))
	if k == "" {
		return domain.UsageKindImage, nil
	}
	if containsString(planKinds, k) {
		return k, nil
	}
	return "", fmt.Errorf("%w: kind must be text, image or video", ErrInvalidInput)
}

// CreateContentPlan builds the slot schedule and stores the plan in memory.
func (w *WebUseCase) CreateContentPlan(ctx context.Context, userID int64, in ContentPlanInput) (*ContentPlan, error) {
	if !containsInt(planDayOptions, in.Days) {
		return nil, fmt.Errorf("%w: days must be one of %v", ErrInvalidInput, planDayOptions)
	}
	if !containsInt(planPerDay, in.PostsPerDay) {
		return nil, fmt.Errorf("%w: posts_per_day must be one of %v", ErrInvalidInput, planPerDay)
	}
	kind, err := normalizePlanKind(in.Kind)
	if err != nil {
		return nil, err
	}
	client, err := w.loadOwnedClient(ctx, userID, in.ClientID)
	if err != nil {
		return nil, err
	}
	if _, _, err := w.resolveLLM(in.Model); err != nil {
		return nil, err
	}

	language := strings.TrimSpace(in.Language)
	if language == "" {
		language = client.Language
	}
	timezone := ""
	if w.accounts != nil {
		if acct, err := w.accounts.Get(ctx, userID); err == nil {
			timezone = acct.Timezone
		}
	}
	loc := domain.LoadTimezone(timezone)
	uiLang := i18n.Default
	if user, err := w.users.FindByID(ctx, userID); err == nil {
		uiLang = i18n.Normalize(user.PreferredLanguage)
	}

	now := time.Now()
	plan := &ContentPlan{
		ID:         newPlanID(),
		UserID:     userID,
		ClientID:   client.ID,
		ClientName: client.Name,
		Days:       in.Days,
		PerDay:     in.PostsPerDay,
		Kind:       kind,
		Theme:      truncateRunes(strings.TrimSpace(in.Theme), 500),
		MasterPlan: truncateRunes(strings.TrimSpace(in.MasterPlan), 2000),
		Language:   language,
		Model:      strings.ToLower(strings.TrimSpace(in.Model)),
		Status:     ContentPlanStatusDraft,
		CreatedAt:  now,
		UpdatedAt:  now,
		uiLang:     uiLang,
		timezone:   loc,
	}
	plan.buildSlots()

	w.planMu.Lock()
	w.prunePlansLocked(now)
	if w.plans == nil {
		w.plans = map[string]*ContentPlan{}
	}
	w.plans[plan.ID] = plan
	snapshot := plan.clone()
	w.planMu.Unlock()
	return snapshot, nil
}

func newPlanID() string { return "plan-" + newBulkJobID() }

// buildSlots fills the plan's slots from the local posting hours.
func (p *ContentPlan) buildSlots() {
	p.Slots = p.Slots[:0]
	now := time.Now().In(p.timezone)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, p.timezone).AddDate(0, 0, 1)
	for d := 0; d < p.Days; d++ {
		for _, h := range planDayHours[p.PerDay] {
			day := start.AddDate(0, 0, d)
			at := time.Date(day.Year(), day.Month(), day.Day(), h, 0, 0, 0, p.timezone).UTC()
			p.Slots = append(p.Slots, ContentPlanSlot{Index: len(p.Slots), At: at, Kind: p.Kind, Keep: true})
		}
	}
}

func (p *ContentPlan) clone() *ContentPlan {
	c := &ContentPlan{
		ID: p.ID, UserID: p.UserID, ClientID: p.ClientID, ClientName: p.ClientName,
		Days: p.Days, PerDay: p.PerDay, Kind: p.Kind, Theme: p.Theme, MasterPlan: p.MasterPlan,
		Language: p.Language, Model: p.Model, Status: p.Status, Busy: p.Busy,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, uiLang: p.uiLang, timezone: p.timezone,
	}
	c.Slots = make([]ContentPlanSlot, len(p.Slots))
	for i, s := range p.Slots {
		s.Variation.Hashtags = append([]string(nil), s.Variation.Hashtags...)
		c.Slots[i] = s
	}
	return c
}

func (w *WebUseCase) prunePlansLocked(now time.Time) {
	for id, plan := range w.plans {
		if plan.Status == ContentPlanStatusSaved && now.Sub(plan.UpdatedAt) > bulkPlanJobTTL {
			delete(w.plans, id)
		}
	}
}

func (w *WebUseCase) findPlan(userID int64, id string) (*ContentPlan, error) {
	w.planMu.Lock()
	defer w.planMu.Unlock()
	plan, ok := w.plans[id]
	if !ok || plan.UserID != userID {
		return nil, ErrContentPlanNotFound
	}
	return plan, nil
}

// ListContentPlans returns the user's plans, newest first.
func (w *WebUseCase) ListContentPlans(userID int64) []*ContentPlan {
	w.planMu.Lock()
	defer w.planMu.Unlock()
	out := make([]*ContentPlan, 0, len(w.plans))
	for _, plan := range w.plans {
		if plan.UserID == userID {
			out = append(out, plan.clone())
		}
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].CreatedAt.After(out[j-1].CreatedAt); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// GetContentPlan returns a snapshot of one plan.
func (w *WebUseCase) GetContentPlan(userID int64, id string) (*ContentPlan, error) {
	plan, err := w.findPlan(userID, id)
	if err != nil {
		return nil, err
	}
	plan.mu.Lock()
	defer plan.mu.Unlock()
	return plan.clone(), nil
}

// UpdateContentPlanSlot edits one slot's caption, format or keep state.
func (w *WebUseCase) UpdateContentPlanSlot(userID int64, id string, index int, patch ContentPlanSlotPatch) (*ContentPlan, error) {
	plan, err := w.findPlan(userID, id)
	if err != nil {
		return nil, err
	}
	plan.mu.Lock()
	defer plan.mu.Unlock()
	if plan.Status == ContentPlanStatusSaving {
		return nil, fmt.Errorf("%w: the plan is being saved", ErrInvalidInput)
	}
	if index < 0 || index >= len(plan.Slots) {
		return nil, fmt.Errorf("%w: slot_index out of range", ErrInvalidInput)
	}
	slot := &plan.Slots[index]
	if patch.Kind != nil {
		kind, err := normalizePlanKind(*patch.Kind)
		if err != nil {
			return nil, err
		}
		slot.Kind = kind
	}
	if patch.Caption != nil {
		caption := strings.TrimSpace(*patch.Caption)
		slot.Variation.Caption = caption
		// A hand-written caption replaces the LLM's platform variants, so
		// publishing falls back to it on every platform.
		slot.Variation.CaptionInstagram = ""
		slot.Variation.CaptionTikTok = ""
		slot.Variation.CaptionLinkedIn = ""
		slot.Generated = true
		slot.Keep = true
	}
	if patch.Keep != nil {
		slot.Keep = *patch.Keep
	}
	plan.UpdatedAt = time.Now()
	return plan.clone(), nil
}

// GenerateContentPlanSlots fills the given slots (nil = every ungenerated
// slot) with up to three LLM variations per call.
func (w *WebUseCase) GenerateContentPlanSlots(ctx context.Context, userID int64, id string, indexes []int) (*ContentPlan, error) {
	plan, err := w.findPlan(userID, id)
	if err != nil {
		return nil, err
	}
	plan.mu.Lock()
	if plan.Busy {
		plan.mu.Unlock()
		return nil, fmt.Errorf("%w: the plan is busy", ErrInvalidInput)
	}
	plan.Busy = true
	plan.mu.Unlock()
	defer func() {
		plan.mu.Lock()
		plan.Busy = false
		plan.UpdatedAt = time.Now()
		plan.mu.Unlock()
	}()

	client, err := w.loadOwnedClient(ctx, userID, plan.ClientID)
	if err != nil {
		return nil, err
	}
	llm, llmName, err := w.resolveLLM(plan.Model)
	if err != nil {
		return nil, err
	}

	plan.mu.Lock()
	if len(indexes) == 0 {
		for i, s := range plan.Slots {
			if !s.Generated {
				indexes = append(indexes, i)
			}
		}
	}
	perDay, days, uiLang, contentLang := plan.PerDay, plan.Days, plan.uiLang, plan.Language
	masterPlan := plan.MasterPlan
	plan.mu.Unlock()
	if len(indexes) == 0 {
		return w.GetContentPlan(userID, id)
	}
	for _, i := range indexes {
		if i < 0 || i >= len(plan.Slots) {
			return nil, fmt.Errorf("%w: slot_index out of range", ErrInvalidInput)
		}
	}

	for start := 0; start < len(indexes); start += 3 {
		end := start + 3
		if end > len(indexes) {
			end = len(indexes)
		}
		group := indexes[start:end]
		if err := requireCredit(ctx, w.accounts, userID, w.textCostEstimate(ctx, llmName)); err != nil {
			return nil, err
		}
		plan.mu.Lock()
		topic := i18n.T(uiLang, "plan.topic_hint", group[0]/max(1, perDay)+1, days, plan.Slots[group[0]].Kind)
		plan.mu.Unlock()
		if masterPlan != "" {
			topic += "\nCampaign master plan: " + masterPlan
		}
		ideas, err := llm.GeneratePostIdeas(ctx, ports.PostIdeasRequest{
			ClientSystemPrompt: buildClientSystemPrompt(*client),
			UserTopic:          topic,
			Lang:               contentLang,
			ImagePromptLang:    string(uiLang),
		})
		if err != nil {
			return nil, fmt.Errorf("generate plan posts: %w", err)
		}
		recordTextUsage(ctx, w.usage, userID, llmName, ideas.CostUSD)
		plan.mu.Lock()
		for j, idx := range group {
			if j >= len(ideas.Variations) {
				break
			}
			plan.Slots[idx].Variation = ideas.Variations[j]
			plan.Slots[idx].Generated = true
			plan.Slots[idx].Keep = true
		}
		plan.UpdatedAt = time.Now()
		plan.mu.Unlock()
	}
	// Clear busy before snapshotting so the generate response is current;
	// the deferred cleanup below is idempotent for the error paths.
	plan.mu.Lock()
	plan.Busy = false
	plan.UpdatedAt = time.Now()
	plan.mu.Unlock()
	return w.GetContentPlan(userID, id)
}

// SetContentPlanSlotMedia stores an uploaded image or video for a slot.
func (w *WebUseCase) SetContentPlanSlotMedia(ctx context.Context, userID int64, id string, index int, data []byte) (*ContentPlan, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: file is required", ErrInvalidInput)
	}
	plan, err := w.findPlan(userID, id)
	if err != nil {
		return nil, err
	}
	ct := sniffContentType(data)
	plan.mu.Lock()
	defer plan.mu.Unlock()
	if plan.Status == ContentPlanStatusSaving {
		return nil, fmt.Errorf("%w: the plan is being saved", ErrInvalidInput)
	}
	if index < 0 || index >= len(plan.Slots) {
		return nil, fmt.Errorf("%w: slot_index out of range", ErrInvalidInput)
	}
	slot := &plan.Slots[index]

	if ext, ok := uploadImageExtensions[ct]; ok {
		if w.imageStore == nil {
			return nil, fmt.Errorf("image storage not configured")
		}
		path, err := w.imageStore.Save(data, ext)
		if err != nil {
			return nil, fmt.Errorf("save plan image: %w", err)
		}
		slot.imagePath, slot.videoPath = path, ""
		if slot.Kind == domain.UsageKindText {
			slot.Kind = domain.UsageKindImage
		}
	} else if ext, ok := uploadVideoExtensions[ct]; ok {
		if w.videoStore == nil {
			return nil, fmt.Errorf("video storage not configured")
		}
		path, err := w.videoStore.Save(data, ext)
		if err != nil {
			return nil, fmt.Errorf("save plan video: %w", err)
		}
		slot.videoPath, slot.imagePath = path, ""
		slot.Kind = domain.UsageKindVideo
	} else {
		return nil, fmt.Errorf("%w: file must be an image or a video", ErrInvalidInput)
	}
	slot.Generated = true
	slot.Keep = true
	plan.UpdatedAt = time.Now()
	return plan.clone(), nil
}

// DeleteContentPlan removes an in-memory plan.
func (w *WebUseCase) DeleteContentPlan(userID int64, id string) error {
	w.planMu.Lock()
	defer w.planMu.Unlock()
	plan, ok := w.plans[id]
	if !ok || plan.UserID != userID {
		return ErrContentPlanNotFound
	}
	if plan.Status == ContentPlanStatusSaving {
		return fmt.Errorf("%w: the plan is being saved", ErrInvalidInput)
	}
	delete(w.plans, id)
	return nil
}

// SaveContentPlan creates and schedules drafts for every kept, generated
// future slot, mirroring the bot's Save button (with optional media).
func (w *WebUseCase) SaveContentPlan(ctx context.Context, userID int64, id string, withMedia bool, chatID int64) (*ContentPlanSaveResult, error) {
	plan, err := w.findPlan(userID, id)
	if err != nil {
		return nil, err
	}
	if w.jobs == nil {
		return nil, ErrPublishNotConfigured
	}
	plan.mu.Lock()
	if plan.Status == ContentPlanStatusSaving {
		plan.mu.Unlock()
		return nil, fmt.Errorf("%w: the plan is being saved", ErrInvalidInput)
	}
	plan.Status = ContentPlanStatusSaving
	plan.Busy = true
	slots := make([]ContentPlanSlot, len(plan.Slots))
	for i, s := range plan.Slots {
		s.Variation.Hashtags = append([]string(nil), s.Variation.Hashtags...)
		slots[i] = s
	}
	model := plan.Model
	plan.mu.Unlock()

	defer func() {
		plan.mu.Lock()
		plan.Busy = false
		if plan.Status == ContentPlanStatusSaving {
			plan.Status = ContentPlanStatusDraft
		}
		plan.UpdatedAt = time.Now()
		plan.mu.Unlock()
	}()

	now := time.Now().UTC()
	saved, failed := 0, 0
	for i := range slots {
		s := slots[i]
		if !s.Generated || !s.Keep || !s.At.After(now) {
			continue
		}
		draft := &domain.PostDraft{
			ClientID:         plan.ClientID,
			UserID:           userID,
			Variation:        i % 3,
			Caption:          s.Variation.Caption,
			CaptionInstagram: s.Variation.CaptionInstagram,
			CaptionTikTok:    s.Variation.CaptionTikTok,
			CaptionLinkedIn:  s.Variation.CaptionLinkedIn,
			Hashtags:         strings.Join(s.Variation.Hashtags, " "),
			ImagePrompt:      s.Variation.ImagePrompt,
			Status:           domain.PostDraftStatusDraft,
		}
		if model != "" {
			name := model
			draft.LLMProvider = &name
		}
		if err := w.postDrafts.Create(ctx, draft); err != nil {
			return nil, fmt.Errorf("create plan draft: %w", err)
		}

		if err := w.attachPlanSlotMedia(ctx, userID, plan.ClientID, &s, draft, withMedia); err != nil {
			_ = w.deleteDraftAssets(ctx, draft.ID)
			_ = w.postDrafts.Delete(ctx, draft.ID)
			failed++
			plan.mu.Lock()
			plan.Slots[i].Error = mediaSaveError(err)
			plan.mu.Unlock()
			continue
		}

		at := s.At
		err := w.postDrafts.Schedule(ctx, draft.ID, at, chatID, func(ctx context.Context, tx *sql.Tx) (int64, error) {
			return w.jobs.EnqueuePublishPost(ctx, tx, draft.ID, chatID, "", at)
		})
		if err != nil {
			_ = w.deleteDraftAssets(ctx, draft.ID)
			_ = w.postDrafts.Delete(ctx, draft.ID)
			failed++
			plan.mu.Lock()
			plan.Slots[i].Error = "scheduling failed"
			plan.mu.Unlock()
			continue
		}

		saved++
		plan.mu.Lock()
		plan.Slots[i].PostDraftID = draft.ID
		plan.Slots[i].Keep = false
		plan.mu.Unlock()
	}

	plan.mu.Lock()
	if saved > 0 {
		plan.Status = ContentPlanStatusSaved
	} else if plan.Status == ContentPlanStatusSaving {
		plan.Status = ContentPlanStatusDraft
	}
	plan.Busy = false
	plan.UpdatedAt = time.Now()
	snapshot := plan.clone()
	plan.mu.Unlock()
	return &ContentPlanSaveResult{Plan: snapshot, Saved: saved, Failed: failed}, nil
}

func mediaSaveError(err error) string {
	if errors.Is(err, domain.ErrInsufficientCredit) {
		return "insufficient credit for media"
	}
	return "media generation failed"
}

// slotNeedsGeneratedMedia reports whether saving the slot requires calling an
// image/video generation provider (no user-uploaded media covers it).
func slotNeedsGeneratedMedia(s *ContentPlanSlot) bool {
	if s.Kind == domain.UsageKindText || s.videoPath != "" {
		return false
	}
	return s.imagePath == "" || s.Kind == domain.UsageKindVideo
}

// attachPlanSlotMedia links the media for a plan slot to its post draft.
func (w *WebUseCase) attachPlanSlotMedia(ctx context.Context, userID, clientID int64, s *ContentPlanSlot, draft *domain.PostDraft, withMedia bool) error {
	postDraftID := draft.ID
	saveImage := func(path, provider string, cost *float64) error {
		return w.generatedImages.Create(ctx, &domain.GeneratedImage{
			ClientID: clientID, UserID: userID, PostDraftID: &postDraftID,
			Provider: provider, Prompt: draft.ImagePrompt, FilePath: path, CostUSD: cost, Status: domain.ImageStatusSaved,
		})
	}
	saveVideo := func(path, provider string, cost *float64) error {
		return w.generatedVideos.Create(ctx, &domain.GeneratedVideo{
			ClientID: clientID, UserID: userID, PostDraftID: &postDraftID,
			Provider: provider, Prompt: draft.ImagePrompt, FilePath: path, CostUSD: cost, Status: domain.VideoStatusSaved,
		})
	}

	if s.videoPath != "" {
		return saveVideo(s.videoPath, ports.MediaProviderUserUpload, nil)
	}
	if s.imagePath != "" && s.Kind != domain.UsageKindVideo {
		return saveImage(s.imagePath, ports.MediaProviderUserUpload, nil)
	}
	if s.Kind == domain.UsageKindText {
		return nil
	}
	if !withMedia {
		// Text-only draft; media can be added later.
		return nil
	}
	if w.imageStore == nil {
		return fmt.Errorf("image storage not configured")
	}

	imagePath, imageProvider := s.imagePath, ports.MediaProviderUserUpload
	var imageCost *float64
	if imagePath == "" {
		provider := defaultImageProvider(w.imageProviders)
		if provider == nil {
			return fmt.Errorf("no image providers configured")
		}
		estimate := domain.ApplyMarkup(estimateImageCostUSD(provider.Name()), w.markups(ctx)[markupKey(domain.UsageKindImage, provider.Name())])
		if err := requireCredit(ctx, w.accounts, userID, estimate); err != nil {
			return err
		}
		asset, err := provider.GenerateImage(ctx, ports.ImageGenerationRequest{Prompt: draft.ImagePrompt, Lang: ""})
		if err != nil {
			return fmt.Errorf("generate plan image: %w", err)
		}
		if imagePath, err = w.imageStore.Save(asset.Data, asset.Extension); err != nil {
			return fmt.Errorf("save plan image: %w", err)
		}
		imageProvider, imageCost = provider.Name(), asset.CostUSD
	}
	if err := saveImage(imagePath, imageProvider, imageCost); err != nil {
		return err
	}
	if s.Kind != domain.UsageKindVideo {
		return nil
	}

	vp := defaultWebVideoProvider(w.videoProviders)
	if vp == nil {
		return fmt.Errorf("no video providers configured")
	}
	if w.videoStore == nil {
		return fmt.Errorf("video storage not configured")
	}
	estimate := domain.ApplyMarkup(estimateVideoCostUSD(vp.Name(), 0), w.markups(ctx)[markupKey(domain.UsageKindVideo, vp.Name())])
	if err := requireCredit(ctx, w.accounts, userID, estimate); err != nil {
		return err
	}
	imageURL, err := w.resolvePublicImageURL(ctx, domain.GeneratedImage{ClientID: clientID, FilePath: imagePath})
	if err != nil {
		return err
	}
	asset, err := vp.GenerateVideo(ctx, ports.VideoGenerationRequest{
		Prompt: ports.DefaultMotionPrompt, ImageURL: imageURL, DurationSeconds: ports.MinVideoDurationSeconds,
	})
	if err != nil {
		return fmt.Errorf("generate plan video: %w", err)
	}
	videoPath, err := w.videoStore.Save(asset.Data, asset.Extension)
	if err != nil {
		return fmt.Errorf("save plan video: %w", err)
	}
	return saveVideo(videoPath, vp.Name(), asset.CostUSD)
}

func defaultWebVideoProvider(providers map[string]ports.VideoProvider) ports.VideoProvider {
	if p, ok := providers[ports.VideoProviderWan25]; ok && p != nil {
		return p
	}
	for _, name := range sortedKeys(providers) {
		if providers[name] != nil {
			return providers[name]
		}
	}
	return nil
}
