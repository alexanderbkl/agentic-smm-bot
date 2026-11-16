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

func newVideoStudioHTTPServer(t *testing.T, withStudio bool) (*httptest.Server, *fakeVideoProjectRepo, *fakeVideoJobQueue, string) {
	t.Helper()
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
		server.SetVideoStudio(application.NewVideoStudio(repo, nil, noopVideoProcessor{}, nil, jobs, store))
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
	repo.projects[7] = &domain.VideoProject{
		ID:        7,
		UserID:    1,
		Title:     "Episode",
		Status:    domain.VideoProjectStatusReady,
		Language:  "en",
		Captions:  map[string]domain.VideoCaptionFile{},
		Shorts:    []domain.VideoShort{},
		Metadata:  map[string]any{"translation_errors": map[string]string{"de": "failed"}},
		CreatedAt: time.Now(),
	}

	resp := doAuthed(t, http.MethodGet, ts.URL+"/api/v1/video-projects", token, nil)
	var list struct {
		Projects []struct {
			ID int64 `json:"id"`
		} `json:"projects"`
		Total int64 `json:"total"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || list.Total != 1 || list.Projects[0].ID != 7 {
		t.Fatalf("unexpected list: %+v (status %d)", list, resp.StatusCode)
	}

	resp = doAuthed(t, http.MethodGet, ts.URL+"/api/v1/video-projects/7", token, nil)
	var project struct {
		ID                int64             `json:"id"`
		Status            string            `json:"status"`
		TranslationErrors map[string]string `json:"translation_errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&project); err != nil {
		t.Fatal(err)
	}
	if project.Status != "ready" || project.TranslationErrors["de"] != "failed" {
		t.Fatalf("unexpected project: %+v", project)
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
