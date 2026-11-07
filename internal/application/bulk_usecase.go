package application

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/imagestore"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// "One-Click Month" bulk planning: generate 10-15 posts (captions + image
// prompts) in a few LLM calls, render their images concurrently, save
// them as drafts and schedule them 48-72h apart. Shared by the Telegram
// bot and the web API; runs entirely in the background and is tracked in
// memory so callers can poll its progress.

const (
	BulkPlanMinPosts     = 10
	BulkPlanMaxPosts     = 15
	BulkPlanDefaultPosts = 12

	BulkPlanStatusRunning   = "running"
	BulkPlanStatusCompleted = "completed"
	BulkPlanStatusFailed    = "failed"

	// bulkPlanConcurrency bounds simultaneous LLM/image provider calls.
	bulkPlanConcurrency = 3
	// bulkPlanPostHour is the local hour scheduled posts go out at.
	bulkPlanPostHour = 10
	bulkPlanJobTTL   = 24 * time.Hour
	bulkPlanTimeout  = 30 * time.Minute
)

// bulkPlanAngles gives each batch of 3 ideas a different content angle so
// a month of posts doesn't repeat itself.
var bulkPlanAngles = []string{
	"educational tip / how-to",
	"customer pain point and how the brand solves it",
	"behind the scenes / brand story",
	"social proof / testimonial-style story",
	"promotional offer with a clear call to action",
	"fun, relatable or trend-friendly content",
	"myth-busting / frequently asked questions",
	"community engagement question or poll",
}

// BulkPlanItem is one generated post of a bulk plan.
type BulkPlanItem struct {
	PostDraftID int64
	Caption     string
	ScheduledAt *time.Time
	ImageID     *int64
	VideoID     *int64
	// Error describes a non-fatal problem with this item (e.g. its image
	// failed or it could not be scheduled); the draft may still exist.
	Error string
}

// BulkPlanJob is a snapshot of a bulk planning run.
type BulkPlanJob struct {
	ID        string
	UserID    int64
	ClientID  int64
	Status    string
	Total     int
	Completed int
	Failed    int
	Error     string
	Items     []BulkPlanItem
	CreatedAt time.Time
	UpdatedAt time.Time
}

// bulkPlanRequest is everything a run needs; callers resolve providers,
// check ownership and reserve credit before starting it.
type bulkPlanRequest struct {
	userID   int64
	clientID int64
	// chatID is the Telegram chat notified when scheduled posts publish;
	// 0 leaves the drafts unscheduled.
	chatID        int64
	client        domain.Client
	theme         string
	lang          string
	imageLang     string
	count         int
	llm           ports.LLMProvider
	llmName       string
	imageProvider ports.ImageProvider
	imageEstimate float64
	// mediaType is the format of every post: text, image or video.
	mediaType string
	// video is set when mediaType is video: each post's image becomes the
	// base frame of an image-to-video generation.
	video    *bulkVideoGen
	timezone string
	onDone   func(BulkPlanJob)
}

// bulkVideoGen carries what the planner needs to turn a post's image into
// a video.
type bulkVideoGen struct {
	provider  ports.VideoProvider
	estimate  float64
	duration  int
	repo      ports.GeneratedVideoRepository
	store     *imagestore.Store
	publicURL func(ctx context.Context, img domain.GeneratedImage) (string, error)
}

// Post media formats of a bulk plan.
const (
	BulkMediaText  = domain.UsageKindText
	BulkMediaImage = domain.UsageKindImage
	BulkMediaVideo = domain.UsageKindVideo
)

// normalizeBulkMediaType validates a requested media type (empty = image).
func normalizeBulkMediaType(mediaType string) (string, error) {
	switch m := strings.ToLower(strings.TrimSpace(mediaType)); m {
	case "":
		return BulkMediaImage, nil
	case BulkMediaText, BulkMediaImage, BulkMediaVideo:
		return m, nil
	}
	return "", fmt.Errorf("%w: media_type must be text, image or video", ErrInvalidInput)
}

type bulkPlanner struct {
	postDrafts      ports.PostDraftRepository
	generatedImages ports.GeneratedImageRepository
	imageStore      *imagestore.Store
	jobs            ports.JobEnqueuer
	usage           ports.UsageRepository
	accounts        ports.AccountRepository

	now      func() time.Time
	randIntn func(n int) int
	spawn    func(fn func())
	// concurrency bounds simultaneous provider calls per run.
	concurrency int

	mu   sync.Mutex
	runs map[string]*BulkPlanJob
}

func newBulkPlanner(
	postDrafts ports.PostDraftRepository,
	generatedImages ports.GeneratedImageRepository,
	imageStore *imagestore.Store,
	jobs ports.JobEnqueuer,
	usage ports.UsageRepository,
	accounts ports.AccountRepository,
) *bulkPlanner {
	return &bulkPlanner{
		postDrafts:      postDrafts,
		generatedImages: generatedImages,
		imageStore:      imageStore,
		jobs:            jobs,
		usage:           usage,
		accounts:        accounts,
		now:             time.Now,
		randIntn:        cryptoIntn,
		spawn:           func(fn func()) { go fn() },
		concurrency:     bulkPlanConcurrency,
		runs:            map[string]*BulkPlanJob{},
	}
}

func cryptoIntn(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}

// normalizeBulkCount validates a requested post count (0 = default).
func normalizeBulkCount(count int) (int, error) {
	if count == 0 {
		return BulkPlanDefaultPosts, nil
	}
	if count < BulkPlanMinPosts || count > BulkPlanMaxPosts {
		return 0, fmt.Errorf("%w: count must be between %d and %d", ErrInvalidInput, BulkPlanMinPosts, BulkPlanMaxPosts)
	}
	return count, nil
}

func bulkPlanBatches(count int) int { return (count + 2) / 3 }

// bulkPlanEstimateUSD is the credit reserved up front for a whole plan.
func bulkPlanEstimateUSD(count int, textEstimate, imageEstimate float64) float64 {
	return float64(bulkPlanBatches(count))*textEstimate + float64(count)*imageEstimate
}

// bulkPlanSchedule returns count publish times: the first the day after
// now at bulkPlanPostHour local time, each following one 2 or 3 days
// later (48-72h), computed on the local calendar so DST shifts keep the
// posting hour stable.
func bulkPlanSchedule(now time.Time, loc *time.Location, count int, randIntn func(int) int) []time.Time {
	local := now.In(loc)
	next := time.Date(local.Year(), local.Month(), local.Day()+1, bulkPlanPostHour, 0, 0, 0, loc)
	out := make([]time.Time, 0, count)
	for i := 0; i < count; i++ {
		out = append(out, next)
		next = next.AddDate(0, 0, 2+randIntn(2))
	}
	return out
}

func newBulkJobID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("bulk-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// start registers a job and runs it in the background, returning the
// initial snapshot.
func (p *bulkPlanner) start(req bulkPlanRequest) (*BulkPlanJob, error) {
	if req.llm == nil {
		return nil, errors.New("no text model configured")
	}
	if p.postDrafts == nil {
		return nil, errors.New("post drafts repository not configured")
	}
	now := p.now()
	job := &BulkPlanJob{
		ID:        newBulkJobID(),
		UserID:    req.userID,
		ClientID:  req.clientID,
		Status:    BulkPlanStatusRunning,
		Total:     req.count,
		CreatedAt: now,
		UpdatedAt: now,
	}
	p.mu.Lock()
	p.pruneLocked(now)
	p.runs[job.ID] = job
	snapshot := cloneBulkJob(job)
	p.mu.Unlock()

	p.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), bulkPlanTimeout)
		defer cancel()
		p.run(ctx, job.ID, req)
	})
	return snapshot, nil
}

// get returns a snapshot of jobID if it belongs to userID.
func (p *bulkPlanner) get(jobID string, userID int64) (*BulkPlanJob, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	job, ok := p.runs[jobID]
	if !ok || job.UserID != userID {
		return nil, false
	}
	return cloneBulkJob(job), true
}

func (p *bulkPlanner) pruneLocked(now time.Time) {
	for id, job := range p.runs {
		if job.Status != BulkPlanStatusRunning && now.Sub(job.UpdatedAt) > bulkPlanJobTTL {
			delete(p.runs, id)
		}
	}
}

func cloneBulkJob(job *BulkPlanJob) *BulkPlanJob {
	c := *job
	c.Items = append([]BulkPlanItem(nil), job.Items...)
	return &c
}

func (p *bulkPlanner) update(jobID string, fn func(job *BulkPlanJob)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if job, ok := p.runs[jobID]; ok {
		fn(job)
		job.UpdatedAt = p.now()
	}
}

func (p *bulkPlanner) finish(jobID string, req bulkPlanRequest, fn func(job *BulkPlanJob)) {
	var snapshot *BulkPlanJob
	p.update(jobID, func(job *BulkPlanJob) {
		fn(job)
		snapshot = cloneBulkJob(job)
	})
	if snapshot != nil && req.onDone != nil {
		req.onDone(*snapshot)
	}
}

func (p *bulkPlanner) run(ctx context.Context, jobID string, req bulkPlanRequest) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("bulk plan %s panicked: %v", jobID, r)
			p.finish(jobID, req, func(job *BulkPlanJob) {
				job.Status = BulkPlanStatusFailed
				job.Error = "internal error"
			})
		}
	}()

	concepts, costShare, err := p.generateConcepts(ctx, req)
	if err != nil {
		log.Printf("bulk plan %s: generate concepts: %v", jobID, err)
		p.finish(jobID, req, func(job *BulkPlanJob) {
			job.Status = BulkPlanStatusFailed
			job.Error = "failed to generate post ideas"
		})
		return
	}
	p.update(jobID, func(job *BulkPlanJob) {
		job.Total = len(concepts)
		job.Items = make([]BulkPlanItem, len(concepts))
	})

	items := make([]BulkPlanItem, len(concepts))
	var wg sync.WaitGroup
	sem := make(chan struct{}, max(1, p.concurrency))
	for i, concept := range concepts {
		wg.Add(1)
		go func(i int, concept ports.PostVariation) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			item := p.buildItem(ctx, req, i, concept, costShare)
			items[i] = item
			p.update(jobID, func(job *BulkPlanJob) {
				job.Items[i] = item
				if item.PostDraftID == 0 {
					job.Failed++
				} else {
					job.Completed++
				}
			})
		}(i, concept)
	}
	wg.Wait()

	p.scheduleItems(ctx, req, items)

	p.finish(jobID, req, func(job *BulkPlanJob) {
		job.Items = items
		job.Completed, job.Failed = 0, 0
		for _, it := range items {
			if it.PostDraftID == 0 {
				job.Failed++
			} else {
				job.Completed++
			}
		}
		job.Status = BulkPlanStatusCompleted
		if job.Completed == 0 {
			job.Status = BulkPlanStatusFailed
			job.Error = "no post could be created"
		}
	})
}

// generateConcepts asks the LLM for ceil(count/3) batches of 3 ideas in
// parallel, each with a different content angle, and returns the first
// count variations plus each one's share of the text cost.
func (p *bulkPlanner) generateConcepts(ctx context.Context, req bulkPlanRequest) ([]ports.PostVariation, *float64, error) {
	batches := bulkPlanBatches(req.count)
	results := make([]*ports.PostIdeasResponse, batches)
	errs := make([]error, batches)
	offset := p.randIntn(len(bulkPlanAngles))

	var wg sync.WaitGroup
	sem := make(chan struct{}, max(1, p.concurrency))
	for b := 0; b < batches; b++ {
		wg.Add(1)
		go func(b int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			angle := bulkPlanAngles[(offset+b)%len(bulkPlanAngles)]
			results[b], errs[b] = req.llm.GeneratePostIdeas(ctx, ports.PostIdeasRequest{
				ClientSystemPrompt: buildClientSystemPrompt(req.client),
				UserTopic:          bulkPlanTopic(req.theme, angle, b+1, batches),
				Lang:               req.lang,
				ImagePromptLang:    req.imageLang,
			})
		}(b)
	}
	wg.Wait()

	var concepts []ports.PostVariation
	var total float64
	var haveCost bool
	var firstErr error
	for b, res := range results {
		if errs[b] != nil || res == nil {
			if firstErr == nil {
				firstErr = errs[b]
			}
			continue
		}
		recordTextUsage(ctx, p.usage, req.userID, req.llmName, res.CostUSD)
		if res.CostUSD != nil {
			total += *res.CostUSD
			haveCost = true
		}
		for _, v := range res.Variations {
			if strings.TrimSpace(v.Caption) == "" && strings.TrimSpace(v.CaptionInstagram) == "" {
				continue
			}
			concepts = append(concepts, v)
		}
	}
	if len(concepts) == 0 {
		if firstErr == nil {
			firstErr = errors.New("empty response")
		}
		return nil, nil, firstErr
	}
	if len(concepts) > req.count {
		concepts = concepts[:req.count]
	}
	var share *float64
	if haveCost {
		s := total / float64(len(concepts))
		share = &s
	}
	return concepts, share, nil
}

func bulkPlanTopic(theme, angle string, batch, batches int) string {
	theme = strings.TrimSpace(theme)
	var b strings.Builder
	if theme != "" {
		fmt.Fprintf(&b, "Monthly content plan. Overall theme: %s.\n", theme)
	} else {
		b.WriteString("Monthly content plan. Pick varied, timely topics that fit the brand's material and goals.\n")
	}
	fmt.Fprintf(&b, "This is batch %d of %d; content angle for this batch: %s.\n", batch, batches, angle)
	b.WriteString("Make the 3 posts clearly different from each other and evergreen enough to be published over the coming weeks (no specific dates).")
	return b.String()
}

// buildItem saves one concept as a draft and, when an image provider is
// configured, renders and attaches its image.
func (p *bulkPlanner) buildItem(ctx context.Context, req bulkPlanRequest, index int, concept ports.PostVariation, costShare *float64) BulkPlanItem {
	caption := concept.Caption
	if strings.TrimSpace(caption) == "" {
		caption = concept.CaptionInstagram
	}
	draft := &domain.PostDraft{
		ClientID:         req.clientID,
		UserID:           req.userID,
		Variation:        index % 3,
		Caption:          caption,
		CaptionInstagram: concept.CaptionInstagram,
		CaptionTikTok:    concept.CaptionTikTok,
		CaptionLinkedIn:  concept.CaptionLinkedIn,
		Hashtags:         strings.Join(concept.Hashtags, " "),
		ImagePrompt:      concept.ImagePrompt,
		Status:           domain.PostDraftStatusDraft,
		CostUSD:          costShare,
	}
	if req.llmName != "" {
		name := req.llmName
		draft.LLMProvider = &name
	}
	if err := p.postDrafts.Create(ctx, draft); err != nil {
		log.Printf("bulk plan: create draft: %v", err)
		return BulkPlanItem{Caption: caption, Error: "failed to save draft"}
	}
	item := BulkPlanItem{PostDraftID: draft.ID, Caption: caption}

	if req.imageProvider == nil || strings.TrimSpace(concept.ImagePrompt) == "" || p.generatedImages == nil || p.imageStore == nil {
		return item
	}
	// Credit is re-checked per image so a plan never overdraws the
	// balance even if other generations ran concurrently.
	if err := requireCredit(ctx, p.accounts, req.userID, req.imageEstimate); err != nil {
		item.Error = "insufficient credit for image"
		return item
	}
	imageID, err := p.generateImage(ctx, req, draft, index)
	if err != nil {
		log.Printf("bulk plan: image for draft %d: %v", draft.ID, err)
		item.Error = "image generation failed"
		return item
	}
	item.ImageID = &imageID
	if req.video == nil {
		return item
	}
	if err := requireCredit(ctx, p.accounts, req.userID, req.video.estimate); err != nil {
		item.Error = "insufficient credit for video"
		return item
	}
	videoID, err := p.generateVideo(ctx, req, draft, index, imageID)
	if err != nil {
		log.Printf("bulk plan: video for draft %d: %v", draft.ID, err)
		item.Error = "video generation failed"
		return item
	}
	item.VideoID = &videoID
	return item
}

// generateVideo renders the post's image into a video and attaches it.
func (p *bulkPlanner) generateVideo(ctx context.Context, req bulkPlanRequest, draft *domain.PostDraft, index int, imageID int64) (int64, error) {
	v := req.video
	img, err := p.generatedImages.FindByID(ctx, imageID)
	if err != nil {
		return 0, fmt.Errorf("load image: %w", err)
	}
	url, err := v.publicURL(ctx, *img)
	if err != nil {
		return 0, err
	}
	record := &domain.GeneratedVideo{
		ClientID:         req.clientID,
		UserID:           req.userID,
		GeneratedImageID: &imageID,
		VariationIndex:   index % 3,
		Provider:         v.provider.Name(),
		Prompt:           ports.DefaultMotionPrompt,
		Status:           domain.VideoStatusGenerating,
	}
	if err := v.repo.Create(ctx, record); err != nil {
		return 0, fmt.Errorf("create video record: %w", err)
	}
	asset, err := v.provider.GenerateVideo(ctx, ports.VideoGenerationRequest{
		Prompt: ports.DefaultMotionPrompt, ImageURL: url, Lang: req.imageLang, DurationSeconds: v.duration,
	})
	if err != nil {
		_ = v.repo.UpdateResult(ctx, record.ID, "", nil, domain.VideoStatusFailed)
		return 0, err
	}
	path, err := v.store.Save(asset.Data, asset.Extension)
	if err != nil {
		_ = v.repo.UpdateResult(ctx, record.ID, "", nil, domain.VideoStatusFailed)
		return 0, fmt.Errorf("save video: %w", err)
	}
	if err := v.repo.UpdateResult(ctx, record.ID, path, asset.CostUSD, domain.VideoStatusCached); err != nil {
		return 0, fmt.Errorf("update video: %w", err)
	}
	if err := v.repo.AttachToPostDraft(ctx, record.ID, draft.ID); err != nil {
		return 0, fmt.Errorf("attach video: %w", err)
	}
	return record.ID, nil
}

func (p *bulkPlanner) generateImage(ctx context.Context, req bulkPlanRequest, draft *domain.PostDraft, index int) (int64, error) {
	record := &domain.GeneratedImage{
		ClientID:       req.clientID,
		UserID:         req.userID,
		PostDraftID:    &draft.ID,
		VariationIndex: index % 3,
		Provider:       req.imageProvider.Name(),
		Prompt:         draft.ImagePrompt,
		Status:         domain.ImageStatusGenerating,
	}
	if err := p.generatedImages.Create(ctx, record); err != nil {
		return 0, fmt.Errorf("create image record: %w", err)
	}
	asset, err := req.imageProvider.GenerateImage(ctx, ports.ImageGenerationRequest{Prompt: draft.ImagePrompt, Lang: req.imageLang})
	if err != nil {
		_ = p.generatedImages.UpdateResult(ctx, record.ID, "", nil, domain.ImageStatusFailed)
		return 0, err
	}
	path, err := p.imageStore.Save(asset.Data, asset.Extension)
	if err != nil {
		_ = p.generatedImages.UpdateResult(ctx, record.ID, "", nil, domain.ImageStatusFailed)
		return 0, fmt.Errorf("save image: %w", err)
	}
	// UpdateResult records the image cost in the usage ledger.
	if err := p.generatedImages.UpdateResult(ctx, record.ID, path, asset.CostUSD, domain.ImageStatusCached); err != nil {
		return 0, fmt.Errorf("update image: %w", err)
	}
	if err := p.generatedImages.AttachToPostDraft(ctx, record.ID, draft.ID); err != nil {
		return 0, fmt.Errorf("attach image: %w", err)
	}
	return record.ID, nil
}

// scheduleItems schedules every saved draft, in order, 48-72h apart.
func (p *bulkPlanner) scheduleItems(ctx context.Context, req bulkPlanRequest, items []BulkPlanItem) {
	if p.jobs == nil || req.chatID == 0 {
		return
	}
	var saved []int
	for i, it := range items {
		if it.PostDraftID != 0 {
			saved = append(saved, i)
		}
	}
	times := bulkPlanSchedule(p.now(), domain.LoadTimezone(req.timezone), len(saved), p.randIntn)
	for n, i := range saved {
		at := times[n]
		draftID := items[i].PostDraftID
		err := p.postDrafts.Schedule(ctx, draftID, at, req.chatID, func(ctx context.Context, tx *sql.Tx) (int64, error) {
			return p.jobs.EnqueuePublishPost(ctx, tx, draftID, req.chatID, "", at)
		})
		if err != nil {
			log.Printf("bulk plan: schedule draft %d: %v", draftID, err)
			items[i].Error = joinItemErrors(items[i].Error, "scheduling failed")
			continue
		}
		scheduled := at
		items[i].ScheduledAt = &scheduled
	}
}

func joinItemErrors(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}
