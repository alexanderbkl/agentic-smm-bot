package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/videostore"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// VideoStudio orchestrates the long-form video pipeline: store the upload,
// enqueue a River job, then transcribe (whisper.cpp), translate captions
// into en/es/ru/de, analyze the video with the LLM, extract vertical shorts
// and mux the full multi-subtitle MP4. HTTP/Telegram handlers stay fast by
// only creating the row + enqueueing; the actual work runs in VideoWorker.
type VideoStudio struct {
	projects  ports.VideoProjectRepository
	clients   ports.ClientRepository
	processor ports.VideoProcessor
	llm       ports.LLMProvider
	// vision is an optional cheap multimodal model used to rank short
	// candidates from frame grids; nil falls back to llm.
	vision ports.VideoTaskRunner
	// translation and analysis are optional dedicated video-task models
	// (refuseless DeepSeek); nil falls back to llm.
	translation ports.VideoTaskRunner
	analysis    ports.VideoTaskRunner
	// accounts and usage charge the per-minute processing price; nil keeps
	// the studio unbilled (tests, dev).
	accounts ports.AccountRepository
	usage    ports.UsageRepository
	jobs     ports.VideoJobEnqueuer
	store    *videostore.Store
	// MaxUploadBytes caps accepted source videos (default 1 GiB).
	MaxUploadBytes int64

	uploadLocks uploadLocks
}

func NewVideoStudio(
	projects ports.VideoProjectRepository,
	clients ports.ClientRepository,
	processor ports.VideoProcessor,
	llm ports.LLMProvider,
	jobs ports.VideoJobEnqueuer,
	store *videostore.Store,
) *VideoStudio {
	return &VideoStudio{
		projects:       projects,
		clients:        clients,
		processor:      processor,
		llm:            llm,
		jobs:           jobs,
		store:          store,
		MaxUploadBytes: 1 << 30,
	}
}

// SetVisionLLM plugs in a cheap multimodal model for ranking shorts from
// frame grids. A nil runner keeps using the main LLM.
func (v *VideoStudio) SetVisionLLM(runner ports.VideoTaskRunner) {
	v.vision = runner
}

// SetTranslationLLM routes transcript translation to runner (the cheap
// refuseless DeepSeek model); nil keeps the main LLM.
func (v *VideoStudio) SetTranslationLLM(runner ports.VideoTaskRunner) {
	v.translation = runner
}

// SetAnalysisLLM routes video title/summary/hook analysis to runner; nil
// keeps the main LLM.
func (v *VideoStudio) SetAnalysisLLM(runner ports.VideoTaskRunner) {
	v.analysis = runner
}

// SetBilling enables the per-minute Video Studio charge. Without it the
// studio runs unbilled (tests, local dev).
func (v *VideoStudio) SetBilling(accounts ports.AccountRepository, usage ports.UsageRepository) {
	v.accounts = accounts
	v.usage = usage
}

// SetJobEnqueuer wires the background queue after the River client has been
// built with this studio's worker (avoiding a construction cycle).
func (v *VideoStudio) SetJobEnqueuer(jobs ports.VideoJobEnqueuer) {
	v.jobs = jobs
}

// ErrVideoTooLarge is returned when an upload exceeds MaxUploadBytes.
var ErrVideoTooLarge = errors.New("video file too large")

// MaxActiveProjectsPerUser caps how many of one user's videos can be waiting
// or processing at once. The video queue runs a single worker (one whisper +
// ffmpeg pipeline at a time on four cores), so without a cap one user could
// upload twenty clips and make everyone else wait behind them.
const MaxActiveProjectsPerUser = 2

// ErrVideoQueueFull is returned when a user already has MaxActiveProjectsPerUser
// videos waiting or processing.
var ErrVideoQueueFull = errors.New("too many videos are already processing")

// CreateProject stores the uploaded source and enqueues processing with the
// given shorts options (zero value = automatic length and count).
func (v *VideoStudio) CreateProject(ctx context.Context, userID int64, clientID *int64, filename string, opts domain.VideoShortsOptions, r io.Reader) (*domain.VideoProject, error) {
	opts, err := validShortsOptions(opts)
	if err != nil {
		return nil, err
	}
	if err := v.checkCanUpload(ctx, userID, clientID); err != nil {
		return nil, err
	}

	dir, err := v.store.NewDir()
	if err != nil {
		return nil, err
	}
	limit := v.maxUploadBytes()
	sourcePath, size, err := v.store.SaveSource(dir, filename, io.LimitReader(r, limit+1))
	if err != nil {
		_ = v.store.Remove(dir)
		return nil, err
	}
	if size > limit {
		_ = v.store.Remove(dir)
		return nil, ErrVideoTooLarge
	}
	return v.createProjectFromSource(ctx, userID, clientID, filename, opts, dir, sourcePath, size)
}

// validShortsOptions validates user-supplied shorts options, mapping
// failures to ErrInvalidInput (HTTP 400).
func validShortsOptions(opts domain.VideoShortsOptions) (domain.VideoShortsOptions, error) {
	valid, err := domain.NewVideoShortsOptions(opts.Length, opts.Count)
	if err != nil {
		return domain.VideoShortsOptions{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	return valid, nil
}

func (v *VideoStudio) maxUploadBytes() int64 {
	if v.MaxUploadBytes <= 0 {
		return 1 << 30
	}
	return v.MaxUploadBytes
}

// checkCanUpload runs the cheap checks that must pass before a source is
// accepted: processing is wired up, the client belongs to the user and the
// user still has a free processing slot.
func (v *VideoStudio) checkCanUpload(ctx context.Context, userID int64, clientID *int64) error {
	if v.jobs == nil {
		return fmt.Errorf("video processing is not configured")
	}
	if clientID != nil && v.clients != nil {
		client, err := v.clients.FindByID(ctx, *clientID)
		if err != nil || client.UserID != userID {
			return ErrForbidden
		}
	}
	if active, err := v.projects.CountActive(ctx, userID); err != nil {
		log.Printf("video studio: count active projects for user %d: %v", userID, err)
	} else if active >= MaxActiveProjectsPerUser {
		return ErrVideoQueueFull
	}
	return nil
}

// createProjectFromSource records a stored source (already inside its own
// project directory) and enqueues processing. dir is removed if the
// project row cannot be created.
func (v *VideoStudio) createProjectFromSource(ctx context.Context, userID int64, clientID *int64, filename string, opts domain.VideoShortsOptions, dir, sourcePath string, size int64) (*domain.VideoProject, error) {
	title := strings.TrimSpace(strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename)))
	if title == "" || title == "." {
		title = "Untitled video"
	}
	project := &domain.VideoProject{
		UserID:          userID,
		ClientID:        clientID,
		Title:           title,
		SourceFilename:  filepath.Base(filename),
		SourcePath:      sourcePath,
		SourceSizeBytes: size,
		Status:          domain.VideoProjectStatusUploaded,
		Transcript:      domain.VideoTranscript{Segments: []domain.VideoTranscriptSegment{}, Words: []domain.VideoTranscriptWord{}},
		Translations:    map[string][]domain.VideoTranscriptSegment{},
		Captions:        map[string]domain.VideoCaptionFile{},
		Shorts:          []domain.VideoShort{},
		ShortsOptions:   opts.Normalized(),
		Metadata:        map[string]any{},
	}
	// Charge once, here: River retries the processing job, so billing inside
	// process() would charge a failed project again on every attempt. A
	// failed probe leaves the project unbilled; processing fails on its own
	// probe anyway.
	charged := 0.0
	if v.processor != nil {
		if info, probeErr := v.processor.Probe(ctx, sourcePath); probeErr == nil && info.Duration > 0 {
			project.DurationSeconds = info.Duration
			project.Width = info.Width
			project.Height = info.Height
			var err error
			charged, err = v.chargeStudio(ctx, project)
			if err != nil {
				_ = v.store.Remove(dir)
				return nil, err
			}
		}
	}
	if err := v.projects.Create(ctx, project); err != nil {
		_ = v.store.Remove(dir)
		return nil, err
	}
	if charged > 0 {
		// Remember the charge so a permanently failed run can be refunded
		// exactly once.
		if err := v.projects.SetChargedAmount(ctx, project.ID, charged); err != nil {
			log.Printf("video studio: record charge for project %d: %v", project.ID, err)
		}
		// The row was created with charged_usd = 0 and updated afterwards;
		// keep the in-memory copy in step so the create response already
		// tells the user what the video cost.
		project.ChargedUSD = charged
	}
	if err := v.jobs.EnqueueProcessVideoProject(ctx, project.ID); err != nil {
		_ = v.projects.UpdateStatus(ctx, project.ID, domain.VideoProjectStatusFailed, "could not queue processing")
		return nil, fmt.Errorf("enqueue video processing: %w", err)
	}
	if err := v.projects.UpdateStatus(ctx, project.ID, domain.VideoProjectStatusQueued, ""); err != nil {
		return nil, err
	}
	project.Status = domain.VideoProjectStatusQueued
	return project, nil
}

// ListProjects returns the user's projects, newest first.
func (v *VideoStudio) ListProjects(ctx context.Context, userID int64, clientID *int64, limit, offset int) ([]domain.VideoProject, int64, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	return v.projects.ListByUserID(ctx, userID, clientID, limit, offset)
}

// GetProject returns a project owned by userID.
func (v *VideoStudio) GetProject(ctx context.Context, userID, projectID int64) (*domain.VideoProject, error) {
	project, err := v.projects.FindByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if project.UserID != userID {
		return nil, domain.ErrVideoProjectNotFound
	}
	return project, nil
}

// RenameProject updates the user-facing title.
func (v *VideoStudio) RenameProject(ctx context.Context, userID, projectID int64, title string) (*domain.VideoProject, error) {
	project, err := v.GetProject(ctx, userID, projectID)
	if err != nil {
		return nil, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("title is required")
	}
	if len([]rune(title)) > 140 {
		title = string([]rune(title)[:140])
	}
	if err := v.projects.UpdateTitle(ctx, projectID, title); err != nil {
		return nil, err
	}
	project.Title = title
	return project, nil
}

// DeleteProject removes the row and every derived file.
func (v *VideoStudio) DeleteProject(ctx context.Context, userID, projectID int64) error {
	project, err := v.GetProject(ctx, userID, projectID)
	if err != nil {
		return err
	}
	if err := v.projects.Delete(ctx, projectID); err != nil {
		return err
	}
	if project.SourcePath != "" {
		if err := v.store.Remove(filepath.Dir(project.SourcePath)); err != nil {
			log.Printf("video studio: remove project %d files: %v", projectID, err)
		}
	}
	return nil
}

// ProcessProject runs the whole pipeline for one project. It is called from
// the River video queue (never from an HTTP request) and checkpoints each
// stage so the UI can poll progress.
// reportProgress records a pipeline stage. Failures are logged and ignored:
// progress is a UX nicety and must never fail a job that is otherwise fine.
func (v *VideoStudio) reportProgress(ctx context.Context, projectID int64, progress int, stage string) {
	if err := v.projects.UpdateProgress(ctx, projectID, progress, stage); err != nil {
		log.Printf("video studio: progress project %d: %v", projectID, err)
	}
}

// ReconcileOrphans fails projects that no live job will ever finish. Call it
// at startup and periodically: a killed worker (OOM, deploy restart) leaves a
// row stuck in "processing" forever, because the code that would have written
// a terminal status never ran.
func (v *VideoStudio) ReconcileOrphans(ctx context.Context) (int64, error) {
	return v.projects.FailOrphaned(ctx,
		"processing was interrupted before it finished (the server restarted or ran out of memory). Upload the video again.")
}

// ProcessProject runs the whole pipeline for one project. finalAttempt is
// true on the last River attempt, after which a failure is permanent and the
// per-minute charge is refunded.
func (v *VideoStudio) ProcessProject(ctx context.Context, projectID int64, finalAttempt bool) error {
	project, err := v.projects.FindByID(ctx, projectID)
	if err != nil {
		return err
	}
	if project.Status == domain.VideoProjectStatusReady {
		return nil
	}
	if project.SourcePath == "" {
		return fmt.Errorf("video project %d has no source file", projectID)
	}
	if err := v.projects.UpdateStatus(ctx, projectID, domain.VideoProjectStatusProcessing, ""); err != nil {
		return err
	}
	if err := v.process(ctx, project); err != nil {
		// Refund before flipping the status: the bot and the web app poll
		// the status, and the failure message should be able to say the
		// charge came back.
		if finalAttempt {
			v.refundProject(ctx, project)
		}
		// Permanent and transient failures both surface to the UI; River
		// retries a couple of times before discarding the job.
		_ = v.projects.UpdateStatus(ctx, projectID, domain.VideoProjectStatusFailed, friendlyVideoError(err))
		return err
	}
	return nil
}

func (v *VideoStudio) process(ctx context.Context, project *domain.VideoProject) error {
	dir := filepath.Dir(project.SourcePath)
	for _, sub := range []string{"captions", "shorts", "work"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return fmt.Errorf("create %s directory: %w", sub, err)
		}
	}

	v.reportProgress(ctx, project.ID, 15, "Reading the video")
	info, err := v.processor.Probe(ctx, project.SourcePath)
	if err != nil {
		return fmt.Errorf("probe video: %w", err)
	}
	if info.Duration <= 0 {
		return fmt.Errorf("video has no readable duration")
	}
	if err := v.projects.UpdateProbe(ctx, project.ID, info); err != nil {
		return err
	}
	project.DurationSeconds = info.Duration
	project.Width = info.Width
	project.Height = info.Height

	v.reportProgress(ctx, project.ID, 25, "Transcribing the audio")
	// 1. Detect language from a short sample, then transcribe everything.
	// "auto" is a valid answer: whisper then detects per window during
	// transcription, and the transcript reports the language it actually
	// used, which is what we persist.
	language := "auto"
	if detected, err := v.processor.DetectLanguage(ctx, project.SourcePath, filepath.Join(dir, "work")); err != nil {
		log.Printf("video studio: detect language project %d: %v", project.ID, err)
	} else if detected != "" {
		language = detected
	}
	// Transcription dominates the runtime of a long video, so map whisper's
	// own 0-100% into the pipeline's 25-50% band rather than holding one
	// number for several minutes.
	transcript, err := v.processor.Transcribe(ctx, project.SourcePath, language, filepath.Join(dir, "work"),
		func(percent int) {
			// whisper.cpp can report past 100% on the last window.
			if percent < 0 {
				percent = 0
			}
			if percent > 100 {
				percent = 100
			}
			v.reportProgress(ctx, project.ID, 25+percent/4, "Transcribing the audio")
		})
	if err != nil {
		return fmt.Errorf("transcribe video: %w", err)
	}
	if transcript == nil {
		transcript = &domain.VideoTranscript{}
	}
	if transcript.Language != "" && transcript.Language != "auto" {
		language = transcript.Language
	}
	if language == "auto" {
		// Nothing spoke (silent video) or nothing recognisable: fall back to
		// the UI's default rather than storing a meaningless "auto".
		language = "en"
	}
	if err := v.projects.UpdateTranscript(ctx, project.ID, language, *transcript); err != nil {
		return err
	}
	project.Language = language
	project.Transcript = *transcript

	wordsPath := filepath.Join(dir, "words.json")
	if err := v.processor.WriteWordJSON(transcript.Words, wordsPath); err != nil {
		return err
	}

	v.reportProgress(ctx, project.ID, 55, "Translating captions")
	// 2. Translate the timed segments into the four UI languages and
	// write SRT/VTT for each.
	translations, captions, translationErrors := v.buildCaptionTracks(ctx, language, transcript.Segments, dir)
	if err := v.projects.UpdateTranslations(ctx, project.ID, translations, captions); err != nil {
		return err
	}
	project.Translations = translations
	project.Captions = captions
	if len(translationErrors) > 0 {
		metadata := map[string]any{"translation_errors": translationErrors}
		if err := v.projects.UpdateMetadata(ctx, project.ID, metadata); err != nil {
			log.Printf("video studio: save translation errors project %d: %v", project.ID, err)
		}
		project.Metadata = metadata
	}

	v.reportProgress(ctx, project.ID, 65, "Building previews")
	// 3. Poster + contact sheet for the UI and the vision analysis.
	posterPath := filepath.Join(dir, "poster.jpg")
	if err := v.processor.Poster(ctx, project.SourcePath, posterPath); err != nil {
		log.Printf("video studio: poster project %d: %v", project.ID, err)
		posterPath = ""
	}
	contactSheetPath := filepath.Join(dir, "contact-sheet.jpg")
	if err := v.processor.ContactSheet(ctx, ports.ContactSheetRequest{
		SourcePath: project.SourcePath, OutputPath: contactSheetPath, Frames: 9,
	}); err != nil {
		log.Printf("video studio: contact sheet project %d: %v", project.ID, err)
		contactSheetPath = ""
	}

	v.reportProgress(ctx, project.ID, 72, "Analysing the video")
	// 4. LLM analysis (vision on the contact sheet + transcript excerpt).
	analysis := v.analyzeVideo(ctx, project, contactSheetPath, transcript.Segments)
	if err := v.projects.UpdateAnalysis(ctx, project.ID, analysis); err != nil {
		return err
	}
	project.Analysis = analysis
	if analysis.Title != "" && shouldReplaceTitle(project.Title) {
		if err := v.projects.UpdateTitle(ctx, project.ID, analysis.Title); err == nil {
			project.Title = analysis.Title
		}
	}

	v.reportProgress(ctx, project.ID, 82, "Picking the best moments")
	// 5. Pick and render the shorts.
	shorts := v.buildShorts(ctx, project, wordsPath, dir, info.Duration)
	if err := v.projects.UpdateShorts(ctx, project.ID, shorts); err != nil {
		return err
	}
	project.Shorts = shorts

	v.reportProgress(ctx, project.ID, 92, "Rendering clips")
	// 6. Full-length MP4 carrying every subtitle track, plus a short
	// burned-in captioned preview.
	assets := domain.VideoProjectAssets{Poster: posterPath, ContactSheet: contactSheetPath}
	if len(transcript.Segments) > 0 {
		subtitledPath := filepath.Join(dir, "full-subtitled.mp4")
		tracks := make([]ports.SubtitleTrack, 0, len(domain.CaptionLanguages))
		for _, lang := range domain.CaptionLanguages {
			caption, ok := captions[lang]
			if !ok || caption.SRT == "" {
				continue
			}
			tracks = append(tracks, ports.SubtitleTrack{Language: lang, Label: domain.CaptionLanguageLabel(lang), Path: caption.SRT})
		}
		if len(tracks) > 0 {
			if err := v.processor.MuxSubtitles(ctx, project.SourcePath, tracks, subtitledPath); err != nil {
				log.Printf("video studio: mux subtitles project %d: %v", project.ID, err)
			} else {
				assets.Subtitled = subtitledPath
			}
		}
	}

	previewSeconds := 45.0
	if info.Duration < previewSeconds {
		previewSeconds = info.Duration
	}
	if previewSeconds > 0.5 {
		previewPath := filepath.Join(dir, "preview.mp4")
		req := ports.VideoClipRequest{
			SourcePath: project.SourcePath,
			OutputPath: previewPath,
			Start:      0,
			End:        previewSeconds,
			Captions:   len(transcript.Words) > 0,
			WordsPath:  wordsPath,
			Style:      "boxed",
		}
		if err := v.processor.RenderClip(ctx, req); err != nil {
			log.Printf("video studio: preview project %d: %v", project.ID, err)
		} else {
			assets.Preview = previewPath
			assets.PreviewSeconds = previewSeconds
		}
	}

	if err := v.projects.UpdateAssets(ctx, project.ID, assets); err != nil {
		return err
	}
	project.Assets = assets

	return v.projects.UpdateStatus(ctx, project.ID, domain.VideoProjectStatusReady, "")
}

func shouldReplaceTitle(title string) bool {
	title = strings.TrimSpace(title)
	return title == "" || title == "Untitled video"
}

// videoStudioPricePerMinuteUSD is the user-facing price for processing one
// minute of source video (transcription, translation, analysis, rendering).
// The refuseless DeepSeek pipeline costs a fraction of a cent per minute, so
// this is margin, not pass-through — adjust here to reprice the studio.
const videoStudioPricePerMinuteUSD = 0.01

// PricePerMinuteUSD reports the per-minute price the studio charges, so the
// web app can label charges and estimates without duplicating the constant.
func (v *VideoStudio) PricePerMinuteUSD() float64 {
	return videoStudioPricePerMinuteUSD
}

// formatVideoChargeUSD renders a studio charge with at least two and at most
// four decimals: $0.10, $0.05, $0.0333.
func formatVideoChargeUSD(amount float64) string {
	if amount < 0 {
		amount = 0
	}
	text := strings.TrimRight(fmt.Sprintf("%.4f", amount), "0")
	if strings.HasSuffix(text, ".") {
		text += "00"
	} else if len(text)-strings.Index(text, ".") == 2 {
		text += "0"
	}
	return "$" + text
}

// chargeStudio debits the per-minute price for project and returns the
// amount charged (0 when billing is not wired). A missing account or ledger
// repository (tests, local dev) leaves the studio unbilled.
func (v *VideoStudio) chargeStudio(ctx context.Context, project *domain.VideoProject) (float64, error) {
	if v.accounts == nil || v.usage == nil || project.DurationSeconds <= 0 {
		return 0, nil
	}
	price := project.DurationSeconds / 60.0 * videoStudioPricePerMinuteUSD
	if price <= 0 {
		return 0, nil
	}
	if err := requireCredit(ctx, v.accounts, project.UserID, price); err != nil {
		return 0, err
	}
	if err := v.usage.Record(ctx, domain.UsageEvent{
		UserID:   project.UserID,
		Kind:     domain.UsageKindVideo,
		Provider: "videostudio",
		CostUSD:  price,
	}); err != nil {
		return 0, fmt.Errorf("charge video studio: %w", err)
	}
	return price, nil
}

// refundProject returns the charge for a permanently failed project, exactly
// once: ClaimRefund flips refunded_at atomically and reports whether this
// call won the race.
func (v *VideoStudio) refundProject(ctx context.Context, project *domain.VideoProject) {
	if v.projects == nil || v.usage == nil || project == nil {
		return
	}
	amount, ok, err := v.projects.ClaimRefund(ctx, project.ID)
	if err != nil {
		log.Printf("video studio: refund project %d: %v", project.ID, err)
		return
	}
	if !ok {
		return
	}
	if err := v.usage.Refund(ctx, project.UserID, amount, "videostudio_refund"); err != nil {
		log.Printf("video studio: refund %s to user %d for project %d: %v", formatCostUSD(amount), project.UserID, project.ID, err)
		return
	}
	log.Printf("video studio: refunded %s to user %d for failed project %d", formatCostUSD(amount), project.UserID, project.ID)
}

func friendlyVideoError(err error) string {
	// The balance check runs before transcription, so this is the common
	// failure for a user who has spent their credit.
	if errors.Is(err, domain.ErrInsufficientCredit) {
		return "Not enough credit for this video. Top up and upload it again."
	}
	message := err.Error()
	if len(message) > 500 {
		message = message[:500]
	}
	return message
}

// --- assets ---------------------------------------------------------------

// VideoAsset is one streamable/downloadable project file.
type VideoAsset struct {
	Path     string
	Filename string
}

// Asset resolves an authenticated project file by kind. Supported kinds:
// source, preview, subtitled, poster, contact, caption-srt, caption-vtt
// (with lang), short, short-poster (with index), short-render (index+lang).
func (v *VideoStudio) Asset(ctx context.Context, userID, projectID int64, kind, lang string, index int) (*VideoAsset, error) {
	project, err := v.GetProject(ctx, userID, projectID)
	if err != nil {
		return nil, err
	}
	base := fmt.Sprintf("video-project-%d", project.ID)
	switch kind {
	case "source":
		return &VideoAsset{Path: project.SourcePath, Filename: base + filepath.Ext(project.SourcePath)}, nil
	case "preview":
		return namedAsset(project.Assets.Preview, base+"-preview.mp4")
	case "subtitled":
		return namedAsset(project.Assets.Subtitled, base+"-subtitled.mp4")
	case "poster":
		return namedAsset(project.Assets.Poster, base+"-poster.jpg")
	case "contact":
		return namedAsset(project.Assets.ContactSheet, base+"-contact-sheet.jpg")
	case "caption-srt", "caption-vtt":
		caption, ok := project.Captions[lang]
		if !ok {
			return nil, domain.ErrVideoProjectNotFound
		}
		if kind == "caption-srt" {
			return namedAsset(caption.SRT, base+"-"+lang+".srt")
		}
		return namedAsset(caption.VTT, base+"-"+lang+".vtt")
	case "short":
		short, err := projectShort(project, index)
		if err != nil {
			return nil, err
		}
		return namedAsset(short.FilePath, fmt.Sprintf("%s-short-%d.mp4", base, index+1))
	case "short-poster":
		short, err := projectShort(project, index)
		if err != nil {
			return nil, err
		}
		return namedAsset(short.ThumbnailPath, fmt.Sprintf("%s-short-%d.jpg", base, index+1))
	case "short-render":
		short, err := projectShort(project, index)
		if err != nil {
			return nil, err
		}
		path := short.Renders[lang]
		return namedAsset(path, fmt.Sprintf("%s-short-%d-%s.mp4", base, index+1, lang))
	default:
		return nil, domain.ErrVideoProjectNotFound
	}
}

func namedAsset(path, filename string) (*VideoAsset, error) {
	if strings.TrimSpace(path) == "" {
		return nil, domain.ErrVideoProjectNotFound
	}
	if _, err := os.Stat(path); err != nil {
		return nil, domain.ErrVideoProjectNotFound
	}
	return &VideoAsset{Path: path, Filename: filename}, nil
}

func projectShort(project *domain.VideoProject, index int) (*domain.VideoShort, error) {
	if index < 0 || index >= len(project.Shorts) {
		return nil, domain.ErrVideoProjectNotFound
	}
	return &project.Shorts[index], nil
}

// RenderShortLanguage renders a short with another language's caption track
// burned in, caching the result in the short's Renders map.
func (v *VideoStudio) RenderShortLanguage(ctx context.Context, userID, projectID int64, index int, lang string) (*domain.VideoShort, error) {
	if !isCaptionLanguage(lang) {
		return nil, fmt.Errorf("unsupported caption language %q", lang)
	}
	project, err := v.GetProject(ctx, userID, projectID)
	if err != nil {
		return nil, err
	}
	short, err := projectShort(project, index)
	if err != nil {
		return nil, err
	}
	caption, ok := project.Captions[lang]
	if !ok || caption.SRT == "" {
		return nil, fmt.Errorf("no %s captions", lang)
	}
	dir := filepath.Dir(project.SourcePath)
	output := filepath.Join(dir, "shorts", fmt.Sprintf("short_%02d_%s.mp4", index+1, lang))
	// short.Start/End already include the render padding, so the language
	// version spans exactly the same frames as the original short.
	if err := v.processor.BurnSRT(ctx, ports.VideoSRTRequest{
		SourcePath:   project.SourcePath,
		SRTPath:      caption.SRT,
		OutputPath:   output,
		Start:        short.Start,
		End:          short.End,
		Vertical:     true,
		Style:        "boxed",
		Title:        short.OverlayTitleFor(lang),
		TitleSeconds: shortTitleSeconds,
	}); err != nil {
		return nil, err
	}
	if short.Renders == nil {
		short.Renders = map[string]string{}
	}
	short.Renders[lang] = output
	if err := v.projects.UpdateShorts(ctx, projectID, project.Shorts); err != nil {
		return nil, err
	}
	return short, nil
}

func isCaptionLanguage(lang string) bool {
	for _, supported := range domain.CaptionLanguages {
		if supported == lang {
			return true
		}
	}
	return false
}
