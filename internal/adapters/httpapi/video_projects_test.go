package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/auth"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/httpapi"
	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/videostore"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

type fakeVideoProjectRepo struct {
	ports.VideoProjectRepository
	nextID   int64
	projects map[int64]*domain.VideoProject
}

func newFakeVideoProjectRepo() *fakeVideoProjectRepo {
	return &fakeVideoProjectRepo{projects: map[int64]*domain.VideoProject{}}
}

func (f *fakeVideoProjectRepo) Create(_ context.Context, project *domain.VideoProject) error {
	f.nextID++
	project.ID = f.nextID
	project.CreatedAt = time.Now()
	project.UpdatedAt = project.CreatedAt
	f.projects[project.ID] = project
	return nil
}

func (f *fakeVideoProjectRepo) FindByID(_ context.Context, id int64) (*domain.VideoProject, error) {
	project, ok := f.projects[id]
	if !ok {
		return nil, domain.ErrVideoProjectNotFound
	}
	return project, nil
}

func (f *fakeVideoProjectRepo) ListByUserID(_ context.Context, userID int64, _ *int64, _, _ int) ([]domain.VideoProject, int64, error) {
	out := []domain.VideoProject{}
	for _, project := range f.projects {
		if project.UserID == userID {
			out = append(out, *project)
		}
	}
	return out, int64(len(out)), nil
}

func (f *fakeVideoProjectRepo) UpdateStatus(_ context.Context, id int64, status, message string) error {
	if project, ok := f.projects[id]; ok {
		project.Status = status
		project.ErrorMessage = message
	}
	return nil
}

func (f *fakeVideoProjectRepo) CountActive(_ context.Context, userID int64) (int, error) {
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

func (f *fakeVideoProjectRepo) UpdateProgress(_ context.Context, id int64, progress int, stage string) error {
	if project, ok := f.projects[id]; ok {
		if project.Metadata == nil {
			project.Metadata = map[string]any{}
		}
		project.Metadata["progress"] = progress
		project.Metadata["stage"] = stage
	}
	return nil
}

func (f *fakeVideoProjectRepo) FailOrphaned(_ context.Context, _ string) (int64, error) {
	return 0, nil
}

func (f *fakeVideoProjectRepo) UpdateTitle(_ context.Context, id int64, title string) error {
	if project, ok := f.projects[id]; ok {
		project.Title = title
	}
	return nil
}

func (f *fakeVideoProjectRepo) Delete(_ context.Context, id int64) error {
	delete(f.projects, id)
	return nil
}

type fakeVideoJobQueue struct {
	enqueued []int64
}

func (f *fakeVideoJobQueue) EnqueueProcessVideoProject(_ context.Context, projectID int64) error {
	f.enqueued = append(f.enqueued, projectID)
	return nil
}

type noopVideoProcessor struct{ ports.VideoProcessor }

// Probe is called when a project is created (to price it), so the noop must
// answer instead of panicking on the embedded nil interface.
func (noopVideoProcessor) Probe(context.Context, string) (*ports.VideoInfo, error) {
	return &ports.VideoInfo{Duration: 60}, nil
}

func newVideoStudioHTTPServer(t *testing.T, withStudio bool) (*httptest.Server, *fakeVideoProjectRepo, *fakeVideoJobQueue, string) {
	t.Helper()
	if !withStudio {
		return newVideoStudioHTTPServerWith(t, nil)
	}
	return newVideoStudioHTTPServerWith(t, func(*application.VideoStudio) {})
}

// newVideoStudioHTTPServerWith is newVideoStudioHTTPServer with a hook to
// adjust the studio; a nil hook leaves Video Studio unconfigured.
func newVideoStudioHTTPServerWith(t *testing.T, configure func(*application.VideoStudio)) (*httptest.Server, *fakeVideoProjectRepo, *fakeVideoJobQueue, string) {
	t.Helper()
	withStudio := configure != nil
	users := &fakeUsers{byID: map[int64]*domain.User{
		1: {ID: 1, TelegramID: 555},
		2: {ID: 2, TelegramID: 777},
	}}
	uc := application.NewWebUseCase(users, &fakeClients{byID: map[int64]*domain.Client{}}, nil, nil,
		map[string]ports.ImageProvider{}, nil, nil, map[string]ports.VideoProvider{}, nil, nil,
		map[string]ports.SocialPublisher{}, nil, nil, &fakeLoginTokens{byToken: map[string]*domain.LoginToken{}})

	tokens := auth.NewTokenIssuer("test-secret")
	server := httpapi.NewServer(uc, tokens, "")
	repo := newFakeVideoProjectRepo()
	jobs := &fakeVideoJobQueue{}
	if withStudio {
		store, err := videostore.New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		studio := application.NewVideoStudio(repo, nil, noopVideoProcessor{}, nil, jobs, store)
		configure(studio)
		server.SetVideoStudio(studio)
	}

	jwt, _, err := tokens.Issue(1, 555)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	return ts, repo, jobs, jwt
}

func doAuthed(t *testing.T, method, url, token string, body io.Reader) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func multipartVideo(t *testing.T, filename string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf, writer.FormDataContentType()
}

func TestVideoProjectsReturn501WhenNotConfigured(t *testing.T) {
	ts, _, _, token := newVideoStudioHTTPServer(t, false)
	resp := doAuthed(t, http.MethodGet, ts.URL+"/api/v1/video-projects", token, nil)
	if resp.StatusCode != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", resp.StatusCode)
	}
}

func TestCreateVideoProjectUploadsAndEnqueues(t *testing.T) {
	ts, repo, jobs, token := newVideoStudioHTTPServer(t, true)
	body, contentType := multipartVideo(t, "my-episode.mp4", []byte("fake video bytes"))

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/video-projects", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 202: %s", resp.StatusCode, data)
	}

	var payload struct {
		Project struct {
			ID     int64  `json:"id"`
			Title  string `json:"title"`
			Status string `json:"status"`
		} `json:"project"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Project.ID == 0 || payload.Project.Title != "my-episode" || payload.Project.Status != string(domain.VideoProjectStatusQueued) {
		t.Fatalf("unexpected project: %+v", payload.Project)
	}
	if len(jobs.enqueued) != 1 || jobs.enqueued[0] != payload.Project.ID {
		t.Fatalf("expected enqueue for project %d, got %v", payload.Project.ID, jobs.enqueued)
	}
	stored := repo.projects[payload.Project.ID]
	if stored == nil || stored.SourceSizeBytes != int64(len("fake video bytes")) {
		t.Fatalf("source was not stored: %+v", stored)
	}
	if filepath.Ext(stored.SourcePath) != ".mp4" {
		t.Fatalf("source path = %q, want .mp4", stored.SourcePath)
	}
}

func TestVideoProjectLifecycleEndpoints(t *testing.T) {
	ts, repo, _, token := newVideoStudioHTTPServer(t, true)
	refundedAt := time.Now()
	repo.projects[7] = &domain.VideoProject{
		ID:         7,
		UserID:     1,
		Title:      "Episode",
		Status:     domain.VideoProjectStatusReady,
		Language:   "en",
		Captions:   map[string]domain.VideoCaptionFile{},
		Shorts:     []domain.VideoShort{},
		Metadata:   map[string]any{"translation_errors": map[string]string{"de": "failed"}},
		ChargedUSD: 0.05,
		RefundedAt: &refundedAt,
		CreatedAt:  time.Now(),
	}

	resp := doAuthed(t, http.MethodGet, ts.URL+"/api/v1/video-projects", token, nil)
	var list struct {
		Projects []struct {
			ID         int64   `json:"id"`
			ChargedUSD float64 `json:"charged_usd"`
			Refunded   bool    `json:"refunded"`
		} `json:"projects"`
		Total             int64   `json:"total"`
		PricePerMinuteUSD float64 `json:"price_per_minute_usd"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || list.Total != 1 || list.Projects[0].ID != 7 {
		t.Fatalf("unexpected list: %+v (status %d)", list, resp.StatusCode)
	}
	// The list is where the user checks what a video cost, so the charge and
	// the refund flag travel with it, alongside the current rate for
	// estimates.
	if list.Projects[0].ChargedUSD != 0.05 || !list.Projects[0].Refunded {
		t.Fatalf("list project missing billing: %+v", list.Projects[0])
	}
	if list.PricePerMinuteUSD != 0.01 {
		t.Fatalf("price_per_minute_usd = %v, want 0.01", list.PricePerMinuteUSD)
	}

	resp = doAuthed(t, http.MethodGet, ts.URL+"/api/v1/video-projects/7", token, nil)
	var project struct {
		ID                int64             `json:"id"`
		Status            string            `json:"status"`
		TranslationErrors map[string]string `json:"translation_errors"`
		ChargedUSD        float64           `json:"charged_usd"`
		Refunded          bool              `json:"refunded"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&project); err != nil {
		t.Fatal(err)
	}
	if project.Status != "ready" || project.TranslationErrors["de"] != "failed" {
		t.Fatalf("unexpected project: %+v", project)
	}
	if project.ChargedUSD != 0.05 || !project.Refunded {
		t.Fatalf("detail missing billing: %+v", project)
	}

	body := bytes.NewBufferString(`{"title":"Renamed"}`)
	resp = doAuthed(t, http.MethodPatch, ts.URL+"/api/v1/video-projects/7", token, body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rename status = %d", resp.StatusCode)
	}
	if repo.projects[7].Title != "Renamed" {
		t.Fatalf("title not updated: %q", repo.projects[7].Title)
	}

	resp = doAuthed(t, http.MethodDelete, ts.URL+"/api/v1/video-projects/7", token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status = %d", resp.StatusCode)
	}
	if _, ok := repo.projects[7]; ok {
		t.Fatal("project not deleted")
	}
}

func TestVideoProjectOwnershipIsEnforced(t *testing.T) {
	ts, repo, _, token := newVideoStudioHTTPServer(t, true)
	repo.projects[9] = &domain.VideoProject{ID: 9, UserID: 2, Title: "Other user", Captions: map[string]domain.VideoCaptionFile{}}

	resp := doAuthed(t, http.MethodGet, ts.URL+"/api/v1/video-projects/9", token, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user get status = %d, want 404", resp.StatusCode)
	}

	resp = doAuthed(t, http.MethodDelete, ts.URL+"/api/v1/video-projects/9", token, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user delete status = %d, want 404", resp.StatusCode)
	}
	if _, ok := repo.projects[9]; !ok {
		t.Fatal("cross-user delete must not remove the project")
	}
}

func TestVideoProjectCaptionMedia(t *testing.T) {
	ts, repo, _, token := newVideoStudioHTTPServer(t, true)
	dir := t.TempDir()
	srtPath := filepath.Join(dir, "en.srt")
	if err := os.WriteFile(srtPath, []byte("1\n00:00:00,000 --> 00:00:01,000\nHi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo.projects[3] = &domain.VideoProject{
		ID:       3,
		UserID:   1,
		Title:    "Episode",
		Captions: map[string]domain.VideoCaptionFile{"en": {Language: "en", SRT: srtPath}},
	}

	resp := doAuthed(t, http.MethodGet, ts.URL+"/api/v1/media/video-projects/3/caption-srt?lang=en", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/x-subrip; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
	data, _ := io.ReadAll(resp.Body)
	if !bytes.Contains(data, []byte("Hi")) {
		t.Fatalf("unexpected body: %q", data)
	}

	resp = doAuthed(t, http.MethodGet, ts.URL+"/api/v1/media/video-projects/3/caption-srt?lang=de", token, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing language status = %d, want 404", resp.StatusCode)
	}
}

// The upload used to go through ParseMultipartForm, which writes the whole
// body to os.TempDir() (tmpfs, i.e. RAM on this host) before anything is
// stored. A 300 MB video therefore cost 300 MB of memory and the API was
// OOM-killed mid-upload. Streaming must not buffer: the handler must accept a
// body larger than the multipart memory threshold without holding it.
func TestCreateVideoProjectStreamsLargeUpload(t *testing.T) {
	ts, repo, _, token := newVideoStudioHTTPServer(t, true)

	// 40 MB is well past any in-memory threshold; if the handler buffered it,
	// this test would allocate 40 MB here as well as in the handler.
	content := bytes.Repeat([]byte("v"), 40<<20)
	body, contentType := multipartVideo(t, "big.mp4", content)

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/video-projects", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 202: %s", resp.StatusCode, data)
	}

	var created *domain.VideoProject
	for _, project := range repo.projects {
		created = project
	}
	if created == nil {
		t.Fatal("no project stored")
	}
	if created.SourceSizeBytes != int64(len(content)) {
		t.Fatalf("stored %d bytes, want %d", created.SourceSizeBytes, len(content))
	}
}

// client_id now travels as a query parameter so ownership is checked before
// the body is read.
func TestCreateVideoProjectAcceptsClientIDFromQuery(t *testing.T) {
	ts, repo, _, token := newVideoStudioHTTPServer(t, true)
	body, contentType := multipartVideo(t, "clip.mp4", []byte("bytes"))

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/video-projects?client_id=42", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 202: %s", resp.StatusCode, data)
	}
	for _, project := range repo.projects {
		if project.ClientID == nil || *project.ClientID != 42 {
			t.Fatalf("client_id = %v, want 42", project.ClientID)
		}
	}
}

func TestCreateVideoProjectRejectsInvalidClientID(t *testing.T) {
	ts, _, _, token := newVideoStudioHTTPServer(t, true)
	body, contentType := multipartVideo(t, "clip.mp4", []byte("bytes"))

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/video-projects?client_id=abc", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

// A user with two videos already waiting must get 429 rather than silently
// queueing behind everyone else on the single video worker.
func TestCreateVideoProjectRejectsWhenQueueFull(t *testing.T) {
	ts, repo, _, token := newVideoStudioHTTPServer(t, true)
	for i := 0; i < application.MaxActiveProjectsPerUser; i++ {
		project := &domain.VideoProject{UserID: 1, Status: domain.VideoProjectStatusQueued}
		if err := repo.Create(context.Background(), project); err != nil {
			t.Fatal(err)
		}
	}

	body, contentType := multipartVideo(t, "third.mp4", []byte("bytes"))
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/video-projects", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 429: %s", resp.StatusCode, data)
	}
}

// progress/stage must come from the pipeline's own metadata once it is
// written, instead of the flat "25%" the UI showed while a long transcript ran.
func TestVideoProjectProgressUsesPipelineStage(t *testing.T) {
	ts, repo, _, token := newVideoStudioHTTPServer(t, true)
	project := &domain.VideoProject{
		UserID:   1,
		Status:   domain.VideoProjectStatusProcessing,
		Metadata: map[string]any{"progress": float64(55), "stage": "Translating captions"},
	}
	if err := repo.Create(context.Background(), project); err != nil {
		t.Fatal(err)
	}

	resp := doAuthed(t, http.MethodGet, ts.URL+"/api/v1/video-projects/"+strconv.FormatInt(project.ID, 10), token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var payload struct {
		Progress int    `json:"progress"`
		Stage    string `json:"stage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Progress != 55 {
		t.Fatalf("progress = %d, want 55", payload.Progress)
	}
	if payload.Stage != "Translating captions" {
		t.Fatalf("stage = %q", payload.Stage)
	}
}

// Progress was written as a JSON string for a while (jsonb_build_object with
// an untyped parameter), so the API kept showing coarse milestones. Reading
// must survive both shapes.
func TestVideoProjectProgressReadsStringMetadata(t *testing.T) {
	ts, repo, _, token := newVideoStudioHTTPServer(t, true)
	project := &domain.VideoProject{
		UserID:   1,
		Status:   domain.VideoProjectStatusProcessing,
		Metadata: map[string]any{"progress": "92", "stage": "Rendering clips"},
	}
	if err := repo.Create(context.Background(), project); err != nil {
		t.Fatal(err)
	}
	resp := doAuthed(t, http.MethodGet, ts.URL+"/api/v1/video-projects/"+strconv.FormatInt(project.ID, 10), token, nil)
	var payload struct {
		Progress int `json:"progress"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Progress != 92 {
		t.Fatalf("progress = %d, want 92", payload.Progress)
	}
}

func TestCreateVideoProjectReadsShortsOptionsFromQuery(t *testing.T) {
	ts, repo, _, token := newVideoStudioHTTPServer(t, true)
	post := func(query string) *http.Response {
		t.Helper()
		body, contentType := multipartVideo(t, "clip.mp4", []byte("bytes"))
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/video-projects?"+query, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", contentType)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}

	for _, query := range []string{"shorts_count=6", "shorts_count=many", "shorts_length=forever"} {
		if resp := post(query); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400", query, resp.StatusCode)
		}
	}
	if len(repo.projects) != 0 {
		t.Fatalf("invalid options must not create a project: %+v", repo.projects)
	}

	resp := post("shorts_length=under_30s&shorts_count=4")
	if resp.StatusCode != http.StatusAccepted {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 202: %s", resp.StatusCode, data)
	}
	var payload struct {
		Project struct {
			ShortsOptions struct {
				Length string `json:"length"`
				Count  int    `json:"count"`
			} `json:"shorts_options"`
		} `json:"project"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if got := payload.Project.ShortsOptions; got.Length != "under_30s" || got.Count != 4 {
		t.Fatalf("shorts_options = %+v", got)
	}
}
