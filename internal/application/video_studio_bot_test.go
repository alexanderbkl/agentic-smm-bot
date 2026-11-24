package application

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/videostore"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// --- video studio test doubles --------------------------------------------

type fakeVideoProjectRepository struct {
	nextID   int64
	projects map[int64]*domain.VideoProject
	err      error
	charged  map[int64]float64
	refunded map[int64]bool
}

func newFakeVideoProjectRepository() *fakeVideoProjectRepository {
	return &fakeVideoProjectRepository{
		projects: map[int64]*domain.VideoProject{},
		charged:  map[int64]float64{},
		refunded: map[int64]bool{},
	}
}

func (f *fakeVideoProjectRepository) SetChargedAmount(_ context.Context, id int64, amountUSD float64) error {
	f.charged[id] = amountUSD
	return nil
}

func (f *fakeVideoProjectRepository) ClaimRefund(_ context.Context, id int64) (float64, bool, error) {
	if f.refunded[id] {
		return 0, false, nil
	}
	amount := f.charged[id]
	if amount <= 0 {
		return 0, false, nil
	}
	f.refunded[id] = true
	return amount, true, nil
}

func (f *fakeVideoProjectRepository) CountActive(_ context.Context, userID int64) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	active := 0
	for _, project := range f.projects {
		if project.UserID != userID {
			continue
		}
		switch project.Status {
		case domain.VideoProjectStatusUploaded, domain.VideoProjectStatusQueued, domain.VideoProjectStatusProcessing:
			active++
		}
	}
	return active, nil
}

func (f *fakeVideoProjectRepository) UpdateProgress(_ context.Context, id int64, progress int, stage string) error {
	if project, ok := f.projects[id]; ok {
		if project.Metadata == nil {
			project.Metadata = map[string]any{}
		}
		project.Metadata["progress"] = progress
		project.Metadata["stage"] = stage
	}
	return nil
}

func (f *fakeVideoProjectRepository) FailOrphaned(_ context.Context, _ string) (int64, error) {
	return 0, nil
}

func (f *fakeVideoProjectRepository) Create(_ context.Context, project *domain.VideoProject) error {
	if f.err != nil {
		return f.err
	}
	f.nextID++
	project.ID = f.nextID
	project.CreatedAt = time.Now()
	project.UpdatedAt = project.CreatedAt
	f.projects[project.ID] = project
	return nil
}

func (f *fakeVideoProjectRepository) FindByID(_ context.Context, id int64) (*domain.VideoProject, error) {
	project, ok := f.projects[id]
	if !ok {
		return nil, domain.ErrVideoProjectNotFound
	}
	return project, nil
}

func (f *fakeVideoProjectRepository) ListByUserID(_ context.Context, userID int64, clientID *int64, limit, offset int) ([]domain.VideoProject, int64, error) {
	var out []domain.VideoProject
	for _, project := range f.projects {
		if project.UserID != userID {
			continue
		}
		if clientID != nil && (project.ClientID == nil || *project.ClientID != *clientID) {
			continue
		}
		out = append(out, *project)
	}
	return out, int64(len(out)), nil
}

func (f *fakeVideoProjectRepository) UpdateStatus(_ context.Context, id int64, status, errorMessage string) error {
	if project, ok := f.projects[id]; ok {
		project.Status = status
		project.ErrorMessage = errorMessage
	}
	return nil
}

func (f *fakeVideoProjectRepository) UpdateProbe(_ context.Context, id int64, info *ports.VideoInfo) error {
	if project, ok := f.projects[id]; ok {
		project.DurationSeconds = info.Duration
		project.Width = info.Width
		project.Height = info.Height
	}
	return nil
}

func (f *fakeVideoProjectRepository) UpdateTranscript(_ context.Context, id int64, language string, transcript domain.VideoTranscript) error {
	if project, ok := f.projects[id]; ok {
		project.Language = language
		project.Transcript = transcript
	}
	return nil
}

func (f *fakeVideoProjectRepository) UpdateTranslations(_ context.Context, id int64, translations map[string][]domain.VideoTranscriptSegment, captions map[string]domain.VideoCaptionFile) error {
	if project, ok := f.projects[id]; ok {
		project.Translations = translations
		project.Captions = captions
	}
	return nil
}

func (f *fakeVideoProjectRepository) UpdateAnalysis(_ context.Context, id int64, analysis domain.VideoAnalysis) error {
	if project, ok := f.projects[id]; ok {
		project.Analysis = analysis
	}
	return nil
}

func (f *fakeVideoProjectRepository) UpdateShorts(_ context.Context, id int64, shorts []domain.VideoShort) error {
	if project, ok := f.projects[id]; ok {
		project.Shorts = shorts
	}
	return nil
}

func (f *fakeVideoProjectRepository) UpdateAssets(_ context.Context, id int64, assets domain.VideoProjectAssets) error {
	if project, ok := f.projects[id]; ok {
		project.Assets = assets
	}
	return nil
}

func (f *fakeVideoProjectRepository) UpdateMetadata(_ context.Context, id int64, metadata map[string]any) error {
	if project, ok := f.projects[id]; ok {
		if project.Metadata == nil {
			project.Metadata = map[string]any{}
		}
		for key, value := range metadata {
			project.Metadata[key] = value
		}
	}
	return nil
}

func (f *fakeVideoProjectRepository) UpdateTitle(_ context.Context, id int64, title string) error {
	if project, ok := f.projects[id]; ok {
		project.Title = title
	}
	return nil
}

func (f *fakeVideoProjectRepository) Delete(_ context.Context, id int64) error {
	delete(f.projects, id)
	return nil
}

type fakeVideoJobEnqueuer struct {
	enqueued []int64
	err      error
}

func (f *fakeVideoJobEnqueuer) EnqueueProcessVideoProject(_ context.Context, projectID int64) error {
	if f.err != nil {
		return f.err
	}
	f.enqueued = append(f.enqueued, projectID)
	return nil
}

// fakeVideoProcessor satisfies ports.VideoProcessor; tests in this file only
// exercise the orchestration/ Telegram layers, so every method is a no-op.
type fakeVideoProcessor struct{}

func (fakeVideoProcessor) Probe(context.Context, string) (*ports.VideoInfo, error) {
	return &ports.VideoInfo{Duration: 60}, nil
}
func (fakeVideoProcessor) DetectLanguage(context.Context, string, string) (string, error) {
	return "en", nil
}
func (fakeVideoProcessor) Transcribe(context.Context, string, string, string, func(int)) (*domain.VideoTranscript, error) {
	return &domain.VideoTranscript{}, nil
}
func (fakeVideoProcessor) WriteWordJSON([]domain.VideoTranscriptWord, string) error { return nil }
func (fakeVideoProcessor) Poster(context.Context, string, string) error             { return nil }
func (fakeVideoProcessor) ContactSheet(context.Context, ports.ContactSheetRequest) error {
	return nil
}
func (fakeVideoProcessor) Activity(context.Context, string) (*ports.VideoActivity, error) {
	return nil, nil
}
func (fakeVideoProcessor) PlanShorts(context.Context, ports.ShortPlanRequest) ([]ports.ShortCandidate, error) {
	return nil, nil
}
func (fakeVideoProcessor) RenderClip(context.Context, ports.VideoClipRequest) error { return nil }
func (fakeVideoProcessor) MuxSubtitles(context.Context, string, []ports.SubtitleTrack, string) error {
	return nil
}
func (fakeVideoProcessor) BurnSRT(context.Context, ports.VideoSRTRequest) error { return nil }

func newVideoStudioTestRig(t *testing.T) (*BotUseCase, *fakeTelegramSender, *fakeVideoProjectRepository, *VideoStudio) {
	t.Helper()
	uc, tg, _, _, _, users, _ := newTestBotUseCase(t)
	if _, _, err := uc.getOrCreateUser(context.Background(), TelegramUser{TelegramID: 999, LanguageCode: "en"}); err != nil {
		t.Fatalf("create user: %v", err)
	}
	_ = users

	store, err := videostore.New(t.TempDir())
	if err != nil {
		t.Fatalf("new video store: %v", err)
	}
	repo := newFakeVideoProjectRepository()
	studio := NewVideoStudio(repo, nil, fakeVideoProcessor{}, nil, &fakeVideoJobEnqueuer{}, store)
	uc.SetVideoStudio(studio)
	return uc, tg, repo, studio
}

func TestHandleVideoStudioButtonShowsMenu(t *testing.T) {
	uc, tg, _, _ := newVideoStudioTestRig(t)
	uc.webUIBaseURL = "https://app.example/"

	if err := uc.HandleVideoStudioButton(context.Background(), 100, TelegramUser{TelegramID: 999, LanguageCode: "en"}); err != nil {
		t.Fatal(err)
	}
	if len(tg.messages) != 1 || !strings.Contains(tg.messages[0], "Video Studio") {
		t.Fatalf("unexpected messages: %v", tg.messages)
	}
	if len(tg.rowsHistory) != 1 {
		t.Fatalf("expected one keyboard, got %d", len(tg.rowsHistory))
	}
	var urls []string
	for _, row := range tg.rowsHistory[0] {
		for _, button := range row {
			if button.URL != "" {
				urls = append(urls, button.URL)
			}
		}
	}
	if len(urls) != 1 || urls[0] != "https://app.example/video-studio" {
		t.Fatalf("unexpected web link: %v", urls)
	}
}

func TestVideoStudioUploadStateCancelAndPrompt(t *testing.T) {
	uc, tg, _, _ := newVideoStudioTestRig(t)

	if err := uc.handleVideoStudioCallback(context.Background(), CallbackQuery{ChatID: 100, TelegramUser: TelegramUser{TelegramID: 999, LanguageCode: "en"}}, "upload"); err != nil {
		t.Fatal(err)
	}
	if _, ok := uc.videoUploadAwaiting.Load(int64(100)); !ok {
		t.Fatal("expected upload state")
	}

	handled, err := uc.HandleVideoStudioText(context.Background(), 100, TelegramUser{TelegramID: 999}, "hello")
	if !handled || err != nil {
		t.Fatalf("text while pending should be handled: handled=%v err=%v", handled, err)
	}
	if !strings.Contains(tg.messages[len(tg.messages)-1], "video") {
		t.Fatalf("expected upload prompt, got %q", tg.messages[len(tg.messages)-1])
	}

	handled, err = uc.HandleVideoStudioText(context.Background(), 100, TelegramUser{TelegramID: 999}, "/cancel")
	if !handled || err != nil {
		t.Fatalf("cancel should be handled: handled=%v err=%v", handled, err)
	}
	if _, ok := uc.videoUploadAwaiting.Load(int64(100)); ok {
		t.Fatal("upload state should be cleared")
	}
	if !strings.Contains(tg.messages[len(tg.messages)-1], "cancelled") {
		t.Fatalf("expected cancellation confirmation, got %q", tg.messages[len(tg.messages)-1])
	}
}

func TestVideoStudioUploadSettingsReachProject(t *testing.T) {
	uc, tg, repo, _ := newVideoStudioTestRig(t)
	ctx := context.Background()
	cb := CallbackQuery{ChatID: 100, MessageID: 55, TelegramUser: TelegramUser{TelegramID: 999, LanguageCode: "en"}}

	if err := uc.handleVideoStudioCallback(ctx, cb, "upload"); err != nil {
		t.Fatal(err)
	}
	if rows := tg.rowsHistory[len(tg.rowsHistory)-1]; len(rows) != 3 || rows[0][0].Text != "✅ ⏱ Auto" || rows[2][0].Text != "✅ ✂️ Auto" {
		t.Fatalf("expected auto defaults on the settings keyboard, got %+v", rows)
	}
	for _, payload := range []string{"len:1m_2m", "cnt:2", "len:bogus", "cnt:9"} {
		if err := uc.handleVideoStudioCallback(ctx, cb, payload); err != nil {
			t.Fatalf("%s: %v", payload, err)
		}
	}
	if len(tg.edits) != 2 {
		t.Fatalf("expected the settings message to be edited twice (invalid taps ignored), got %d: %v", len(tg.edits), tg.edits)
	}
	if last := tg.edits[len(tg.edits)-1]; !strings.Contains(last, "1–2 min") || !strings.Contains(last, "number: 2") {
		t.Fatalf("settings summary not updated: %q", last)
	}
	rows := tg.rowsHistory[len(tg.rowsHistory)-1]
	if rows[1][0].Text != "✅ 1–2 min" || rows[2][2].Text != "✅ 2" {
		t.Fatalf("selected options not marked: %+v", rows)
	}

	handled, err := uc.HandleVideoStudioVideo(ctx, 100, TelegramUser{TelegramID: 999}, "file-id", "fight.mp4", 1000)
	if !handled || err != nil {
		t.Fatalf("expected upload to be handled, got handled=%v err=%v", handled, err)
	}
	if len(repo.projects) != 1 {
		t.Fatalf("expected one project, got %d", len(repo.projects))
	}
	for _, project := range repo.projects {
		want := domain.VideoShortsOptions{Length: domain.ShortsLength1mTo2m, Count: 2}
		if project.ShortsOptions != want {
			t.Fatalf("project shorts options = %+v, want %+v", project.ShortsOptions, want)
		}
	}
}

func TestVideoStudioRefusesOversizedTelegramUpload(t *testing.T) {
	uc, tg, repo, _ := newVideoStudioTestRig(t)
	uc.videoUploadAwaiting.Store(int64(100), domain.VideoShortsOptions{})

	handled, err := uc.HandleVideoStudioVideo(context.Background(), 100, TelegramUser{TelegramID: 999}, "file-id", "big.mp4", 21<<20)
	if !handled || err != nil {
		t.Fatalf("expected handled refusal, got handled=%v err=%v", handled, err)
	}
	if len(repo.projects) != 0 {
		t.Fatalf("no project should be created for an oversized upload: %+v", repo.projects)
	}
	if msg := tg.messages[len(tg.messages)-1]; !strings.Contains(msg, "20 MB") {
		t.Fatalf("expected size explanation, got %q", msg)
	}
}

func TestVideoStudioRejectsNonVideoDocument(t *testing.T) {
	uc, tg, repo, _ := newVideoStudioTestRig(t)
	uc.videoUploadAwaiting.Store(int64(100), domain.VideoShortsOptions{})

	handled, err := uc.HandleVideoStudioDocument(context.Background(), 100, TelegramUser{TelegramID: 999}, "file-id", "notes.txt", "text/plain", 100)
	if !handled || err != nil {
		t.Fatalf("expected handled rejection, got handled=%v err=%v", handled, err)
	}
	if len(repo.projects) != 0 {
		t.Fatalf("no project should be created: %+v", repo.projects)
	}
	if msg := tg.messages[len(tg.messages)-1]; !strings.Contains(msg, "isn't a video") {
		t.Fatalf("expected invalid-file message, got %q", msg)
	}
	if _, ok := uc.videoUploadAwaiting.Load(int64(100)); !ok {
		t.Fatal("upload state should stay pending after a non-video document")
	}
}

func TestDeliverVideoStudioCaptionsSendsOneSRTPerLanguage(t *testing.T) {
	uc, tg, _, _ := newVideoStudioTestRig(t)

	dir := t.TempDir()
	captions := map[string]domain.VideoCaptionFile{}
	for _, lang := range domain.CaptionLanguages {
		path := filepath.Join(dir, lang+".srt")
		if err := os.WriteFile(path, []byte("1\n00:00:00,000 --> 00:00:01,000\nHi\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		captions[lang] = domain.VideoCaptionFile{Language: lang, SRT: path}
	}
	project := domain.VideoProject{ID: 5, Captions: captions}

	if err := uc.deliverVideoStudioCaptions(100, "en", project); err != nil {
		t.Fatal(err)
	}
	if tg.documents != len(domain.CaptionLanguages) {
		t.Fatalf("got %d documents, want %d", tg.documents, len(domain.CaptionLanguages))
	}
}

func TestDeliverVideoStudioShortsSendsVideos(t *testing.T) {
	uc, tg, _, _ := newVideoStudioTestRig(t)

	dir := t.TempDir()
	path := filepath.Join(dir, "short.mp4")
	if err := os.WriteFile(path, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	project := domain.VideoProject{
		ID: 5,
		Shorts: []domain.VideoShort{
			{Index: 0, Title: "Great clip", Hook: "Watch this", FilePath: path},
			{Index: 1, Title: "", FilePath: path},
		},
	}

	if err := uc.deliverVideoStudioShorts(100, "en", project); err != nil {
		t.Fatal(err)
	}
	if tg.videos != 2 {
		t.Fatalf("got %d videos, want 2", tg.videos)
	}
	if !strings.Contains(tg.messages[1], "Great clip") || !strings.Contains(tg.messages[1], "Watch this") {
		t.Fatalf("short caption missing title/hook: %q", tg.messages[1])
	}
}

func TestVideoStudioDeleteFlow(t *testing.T) {
	uc, tg, repo, _ := newVideoStudioTestRig(t)
	project := &domain.VideoProject{ID: 1, UserID: 1, Title: "Episode", Status: domain.VideoProjectStatusReady}
	repo.projects[1] = project

	if err := uc.handleVideoStudioCallback(context.Background(), CallbackQuery{ChatID: 100, TelegramUser: TelegramUser{TelegramID: 999, LanguageCode: "en"}}, "delete:1"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tg.messages[len(tg.messages)-1], "Delete") {
		t.Fatalf("expected confirmation, got %q", tg.messages[len(tg.messages)-1])
	}

	if err := uc.handleVideoStudioCallback(context.Background(), CallbackQuery{ChatID: 100, TelegramUser: TelegramUser{TelegramID: 999, LanguageCode: "en"}}, "delete_confirm:1"); err != nil {
		t.Fatal(err)
	}
	if len(repo.projects) != 0 {
		t.Fatalf("project should be deleted: %+v", repo.projects)
	}
	if !strings.Contains(tg.messages[len(tg.messages)-1], "deleted") {
		t.Fatalf("expected deletion confirmation, got %q", tg.messages[len(tg.messages)-1])
	}
}

func TestVideoStudioProjectViewShowsStatusAndActions(t *testing.T) {
	uc, tg, repo, _ := newVideoStudioTestRig(t)
	repo.projects[1] = &domain.VideoProject{
		ID:              1,
		UserID:          1,
		Title:           "Episode",
		Status:          domain.VideoProjectStatusReady,
		DurationSeconds: 65,
		Language:        "en",
		Analysis:        domain.VideoAnalysis{Summary: "A talk about pricing."},
		Captions:        map[string]domain.VideoCaptionFile{"en": {Language: "en"}},
		Shorts:          []domain.VideoShort{{Index: 0, Title: "Clip"}},
	}

	if err := uc.handleVideoStudioCallback(context.Background(), CallbackQuery{ChatID: 100, TelegramUser: TelegramUser{TelegramID: 999, LanguageCode: "en"}}, "view:1"); err != nil {
		t.Fatal(err)
	}
	msg := tg.messages[len(tg.messages)-1]
	for _, want := range []string{"Episode", "1:05", "A talk about pricing.", "Captions", "Shorts"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("project view missing %q:\n%s", want, msg)
		}
	}
}

// The charge is surfaced everywhere the user looks at a video: the upload
// confirmation, the project list and the project detail screen.
func TestVideoStudioShowsChargeAndRefund(t *testing.T) {
	uc, tg, repo, studio := newVideoStudioTestRig(t)
	studio.SetBilling(fakeAccounts{balance: 1}, &recordingUsage{})
	ctx := context.Background()

	// An upload is charged at creation and the confirmation says how much.
	uc.videoUploadAwaiting.Store(int64(100), domain.VideoShortsOptions{})
	if _, err := uc.HandleVideoStudioVideo(ctx, 100, TelegramUser{TelegramID: 999, LanguageCode: "en"}, "file-id", "garden.mp4", 1000); err != nil {
		t.Fatal(err)
	}
	received := tg.messages[len(tg.messages)-1]
	if !strings.Contains(received, "Charged: $0.01 for 1:00 ($0.01 per minute)") {
		t.Fatalf("upload confirmation missing the charge: %q", received)
	}

	var project domain.VideoProject
	for _, stored := range repo.projects {
		project = *stored
	}
	if project.ChargedUSD <= 0 {
		t.Fatalf("project not billed in memory: %+v", project)
	}
	project.Status = domain.VideoProjectStatusReady
	project.Captions = map[string]domain.VideoCaptionFile{"en": {Language: "en", SRT: "en.srt"}}
	project.DurationSeconds = 300

	text := uc.videoStudioProjectText(i18n.English, project)
	if !strings.Contains(text, "Charged: $0.01") || !strings.Contains(text, "5:00") {
		t.Fatalf("detail text missing the charge: %q", text)
	}

	refunded := time.Now()
	refundedProject := project
	refundedProject.RefundedAt = &refunded
	text = uc.videoStudioProjectText(i18n.English, refundedProject)
	if !strings.Contains(text, "Refunded: $0.01") {
		t.Fatalf("detail text missing the refund: %q", text)
	}

	// The list carries the price on the button and the total in the header.
	*repo.projects[project.ID] = project
	if err := uc.sendVideoStudioProjects(ctx, 100, TelegramUser{TelegramID: 999, LanguageCode: "en"}); err != nil {
		t.Fatal(err)
	}
	header := tg.messages[len(tg.messages)-1]
	if !strings.Contains(header, "Charged in total: $0.01") {
		t.Fatalf("list header missing the total: %q", header)
	}
	rows := tg.rowsHistory[len(tg.rowsHistory)-1]
	if want := project.Title + " · $0.01 · ready"; rows[0][0].Text != want {
		t.Fatalf("list button missing the price: %q, want %q", rows[0][0].Text, want)
	}
}
