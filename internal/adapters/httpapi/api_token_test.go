package httpapi_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/auth"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/httpapi"
	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/imagestore"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

var (
	testPNG = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)
	testMP4 = []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom\x00\x00\x00\x08free")
)

// --- in-memory fakes for the full parity flow ------------------------------

type memAPITokenRepo struct {
	mu     sync.Mutex
	rows   map[int64]*domain.APIToken
	nextID int64
}

func (m *memAPITokenRepo) Create(_ context.Context, t *domain.APIToken) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	t.ID, t.CreatedAt = m.nextID, time.Now()
	cp := *t
	m.rows[t.ID] = &cp
	return nil
}
func (m *memAPITokenRepo) ListByUserID(_ context.Context, userID int64) ([]domain.APIToken, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.APIToken
	for _, t := range m.rows {
		if t.UserID == userID {
			out = append(out, *t)
		}
	}
	return out, nil
}
func (m *memAPITokenRepo) Delete(_ context.Context, userID, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.rows[id]; !ok || t.UserID != userID {
		return domain.ErrAPITokenNotFound
	}
	delete(m.rows, id)
	return nil
}
func (m *memAPITokenRepo) GetByHash(_ context.Context, h string) (*domain.APIToken, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.rows {
		if t.TokenHash == h {
			cp := *t
			return &cp, nil
		}
	}
	return nil, domain.ErrAPITokenNotFound
}
func (m *memAPITokenRepo) UpdateLastUsed(_ context.Context, id int64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.rows[id]; ok {
		t.LastUsedAt = &at
	}
	return nil
}
func (m *memAPITokenRepo) lastUsed(id int64) *time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.rows[id]; ok {
		return t.LastUsedAt
	}
	return nil
}

type fullDrafts struct {
	mu     sync.Mutex
	rows   map[int64]*domain.PostDraft
	nextID int64
	chatID int64
}

func (m *fullDrafts) Create(_ context.Context, d *domain.PostDraft) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	d.ID = m.nextID
	cp := *d
	m.rows[d.ID] = &cp
	return nil
}
func (m *fullDrafts) ListByClientID(_ context.Context, clientID int64) ([]domain.PostDraft, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.PostDraft
	for _, d := range m.rows {
		if d.ClientID == clientID {
			out = append(out, *d)
		}
	}
	return out, nil
}
func (m *fullDrafts) FindByID(_ context.Context, id int64) (*domain.PostDraft, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.rows[id]
	if !ok {
		return nil, domain.ErrPostDraftNotFound
	}
	cp := *d
	return &cp, nil
}
func (m *fullDrafts) Delete(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rows, id)
	return nil
}
func (m *fullDrafts) UpdateContent(_ context.Context, id int64, caption, ig, tt, li, hashtags string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.rows[id]
	if !ok {
		return domain.ErrPostDraftNotFound
	}
	d.Caption, d.CaptionInstagram, d.CaptionTikTok, d.CaptionLinkedIn, d.Hashtags = caption, ig, tt, li, hashtags
	return nil
}

func (m *fullDrafts) UpdateStatus(_ context.Context, id int64, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[id].Status = status
	return nil
}
func (m *fullDrafts) Schedule(ctx context.Context, id int64, at time.Time, chatID int64, enqueue func(context.Context, *sql.Tx) (int64, error)) error {
	if _, err := enqueue(ctx, nil); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[id].Status = domain.PostDraftStatusScheduled
	m.chatID = chatID
	return nil
}

type mediaRow struct {
	img *domain.GeneratedImage
	vid *domain.GeneratedVideo
}

type memMedia struct {
	mu     sync.Mutex
	rows   map[int64]mediaRow
	nextID int64
}

func (m *memMedia) create(r mediaRow) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	m.rows[m.nextID] = r
	return m.nextID
}

type memImages struct{ memMedia }

func (m *memImages) Create(_ context.Context, img *domain.GeneratedImage) error {
	cp := *img
	img.ID = m.create(mediaRow{img: &cp})
	m.mu.Lock()
	m.rows[img.ID].img.ID = img.ID
	m.mu.Unlock()
	return nil
}
func (m *memImages) FindByID(_ context.Context, id int64) (*domain.GeneratedImage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rows[id]
	if !ok {
		return nil, domain.ErrGeneratedImageNotFound
	}
	cp := *r.img
	return &cp, nil
}
func (m *memImages) list(match func(*domain.GeneratedImage) bool) []domain.GeneratedImage {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.GeneratedImage
	for _, r := range m.rows {
		if match(r.img) {
			out = append(out, *r.img)
		}
	}
	return out
}
func (m *memImages) ListByClientID(_ context.Context, clientID int64) ([]domain.GeneratedImage, error) {
	return m.list(func(i *domain.GeneratedImage) bool { return i.ClientID == clientID }), nil
}
func (m *memImages) ListByPostDraftID(_ context.Context, draftID int64) ([]domain.GeneratedImage, error) {
	return m.list(func(i *domain.GeneratedImage) bool { return i.PostDraftID != nil && *i.PostDraftID == draftID }), nil
}
func (m *memImages) AttachToPostDraft(_ context.Context, id, draftID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[id].img.PostDraftID = &draftID
	m.rows[id].img.Status = domain.ImageStatusSaved
	return nil
}
func (m *memImages) UpdateResult(_ context.Context, id int64, path string, cost *float64, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[id].img.FilePath, m.rows[id].img.CostUSD, m.rows[id].img.Status = path, cost, status
	return nil
}
func (m *memImages) Delete(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rows, id)
	return nil
}

type memVideos struct{ memMedia }

func (m *memVideos) Create(_ context.Context, v *domain.GeneratedVideo) error {
	cp := *v
	v.ID = m.create(mediaRow{vid: &cp})
	m.mu.Lock()
	m.rows[v.ID].vid.ID = v.ID
	m.mu.Unlock()
	return nil
}
func (m *memVideos) FindByID(_ context.Context, id int64) (*domain.GeneratedVideo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rows[id]
	if !ok {
		return nil, domain.ErrGeneratedVideoNotFound
	}
	cp := *r.vid
	return &cp, nil
}
func (m *memVideos) list(match func(*domain.GeneratedVideo) bool) []domain.GeneratedVideo {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.GeneratedVideo
	for _, r := range m.rows {
		if match(r.vid) {
			out = append(out, *r.vid)
		}
	}
	return out
}
func (m *memVideos) ListByClientID(_ context.Context, clientID int64) ([]domain.GeneratedVideo, error) {
	return m.list(func(v *domain.GeneratedVideo) bool { return v.ClientID == clientID }), nil
}
func (m *memVideos) ListByPostDraftID(_ context.Context, draftID int64) ([]domain.GeneratedVideo, error) {
	return m.list(func(v *domain.GeneratedVideo) bool { return v.PostDraftID != nil && *v.PostDraftID == draftID }), nil
}
func (m *memVideos) AttachToPostDraft(_ context.Context, id, draftID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[id].vid.PostDraftID = &draftID
	m.rows[id].vid.Status = domain.VideoStatusSaved
	return nil
}
func (m *memVideos) UpdateResult(_ context.Context, id int64, path string, cost *float64, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[id].vid.FilePath, m.rows[id].vid.CostUSD, m.rows[id].vid.Status = path, cost, status
	return nil
}
func (m *memVideos) Delete(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rows, id)
	return nil
}

type fakeImageProvider struct {
	mu        sync.Mutex
	editCalls []ports.ImageEditRequest
}

func (f *fakeImageProvider) Name() string { return ports.ImageProviderDALLE }
func (f *fakeImageProvider) GenerateImage(context.Context, ports.ImageGenerationRequest) (*ports.GeneratedImageAsset, error) {
	return &ports.GeneratedImageAsset{Data: testPNG, Extension: ".png"}, nil
}
func (f *fakeImageProvider) EditImage(_ context.Context, req ports.ImageEditRequest) (*ports.GeneratedImageAsset, error) {
	f.mu.Lock()
	f.editCalls = append(f.editCalls, req)
	f.mu.Unlock()
	return &ports.GeneratedImageAsset{Data: testPNG, Extension: ".png"}, nil
}

type fakeVideoProvider struct{}

func (fakeVideoProvider) Name() string { return ports.VideoProviderWan25 }
func (fakeVideoProvider) GenerateVideo(context.Context, ports.VideoGenerationRequest) (*ports.GeneratedVideoAsset, error) {
	return &ports.GeneratedVideoAsset{Data: testMP4, Extension: ".mp4"}, nil
}

type fakeStorage struct{}

func (fakeStorage) UploadPublic(_ context.Context, key string, _ []byte, _ string) (string, error) {
	return "https://cdn.test/" + key, nil
}
func (fakeStorage) PresignGetURL(_ context.Context, key string, _ time.Duration) (string, error) {
	return "https://cdn.test/" + key, nil
}

type fakePublisher struct{ calls int }

func (f *fakePublisher) PublishPost(context.Context, *domain.Client, ports.PublishOptions) (string, error) {
	f.calls++
	return "ig_media_1", nil
}

type fakeJobs struct{ calls int }

func (f *fakeJobs) EnqueuePublishPost(context.Context, *sql.Tx, int64, int64, string, time.Time) (int64, error) {
	f.calls++
	return int64(f.calls), nil
}

type parityEnv struct {
	ts        *httptest.Server
	jwt       string
	tokens    *memAPITokenRepo
	drafts    *fullDrafts
	images    *memImages
	imgProv   *fakeImageProvider
	publisher *fakePublisher
	jobs      *fakeJobs
	clients   *fakeClients
}

func newParityServer(t *testing.T) *parityEnv {
	t.Helper()
	users := &fakeUsers{byID: map[int64]*domain.User{
		1: {ID: 1, TelegramID: 555, FirstName: "Ada"},
		2: {ID: 2, TelegramID: 777},
	}}
	clients := &fakeClients{byID: map[int64]*domain.Client{}, nextID: 100}
	imgStore, err := imagestore.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	vidStore, err := imagestore.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	env := &parityEnv{
		tokens:    &memAPITokenRepo{rows: map[int64]*domain.APIToken{}},
		drafts:    &fullDrafts{rows: map[int64]*domain.PostDraft{}},
		images:    &memImages{memMedia{rows: map[int64]mediaRow{}}},
		imgProv:   &fakeImageProvider{},
		publisher: &fakePublisher{},
		jobs:      &fakeJobs{},
		clients:   clients,
	}
	uc := application.NewWebUseCase(users, clients, nil, env.drafts,
		map[string]ports.ImageProvider{ports.ImageProviderDALLE: env.imgProv}, env.images, imgStore,
		map[string]ports.VideoProvider{ports.VideoProviderWan25: fakeVideoProvider{}}, &memVideos{memMedia{rows: map[int64]mediaRow{}}}, vidStore,
		map[string]ports.SocialPublisher{ports.PublisherInstagram: env.publisher, ports.PublisherTikTok: env.publisher}, fakeStorage{}, env.jobs,
		&fakeLoginTokens{byToken: map[string]*domain.LoginToken{}})
	issuer := auth.NewTokenIssuer("test-secret")
	server := httpapi.NewServer(uc, issuer, "")
	server.SetAPITokens(application.NewAPITokenUseCase(env.tokens, users))
	env.ts = httptest.NewServer(server.Handler())
	t.Cleanup(env.ts.Close)
	env.jwt, _, err = issuer.Issue(1, 555)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func (e *parityEnv) createToken(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	resp, out := doRequest(t, http.MethodPost, e.ts.URL+"/api/v1/settings/tokens", e.jwt, "application/json", jsonBody(body))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create token: %d %v", resp.StatusCode, out)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("raw token response must not be cached")
	}
	return out
}

func waitForStatus(t *testing.T, url, token, want string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		resp, out := doRequest(t, http.MethodGet, url, token, "", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("poll %s: %d %v", url, resp.StatusCode, out)
		}
		if out["status"] == want {
			return out
		}
		if time.Now().After(deadline) {
			t.Fatalf("poll %s: status %v, want %s", url, out["status"], want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func idString(v any) string {
	f, _ := v.(float64)
	return strconv.FormatInt(int64(f), 10)
}

// --- tests -------------------------------------------------------------------

func TestAPITokenManagement(t *testing.T) {
	env := newParityServer(t)
	base := env.ts.URL + "/api/v1/settings/tokens"

	created := env.createToken(t, map[string]any{"name": "Zapier"})
	raw, _ := created["raw_token"].(string)
	if !strings.HasPrefix(raw, domain.APITokenPrefix) || created["name"] != "Zapier" || !strings.HasPrefix(raw, created["prefix"].(string)) {
		t.Fatalf("unexpected create response: %v", created)
	}

	resp, list := doRequest(t, http.MethodGet, base, env.jwt, "", nil)
	tokens, _ := list["tokens"].([]any)
	if resp.StatusCode != http.StatusOK || len(tokens) != 1 {
		t.Fatalf("list: %d %v", resp.StatusCode, list)
	}
	item := tokens[0].(map[string]any)
	if _, leaked := item["raw_token"]; leaked {
		t.Fatal("list must never include raw_token")
	}
	if _, leaked := item["token_hash"]; leaked {
		t.Fatal("list must never include token_hash")
	}

	// Validation errors.
	if resp, _ := doRequest(t, http.MethodPost, base, env.jwt, "application/json", jsonBody(map[string]any{"name": ""})); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("blank name: want 400, got %d", resp.StatusCode)
	}
	past := time.Now().Add(-time.Hour).Format(time.RFC3339)
	if resp, _ := doRequest(t, http.MethodPost, base, env.jwt, "application/json", jsonBody(map[string]any{"name": "x", "expires_at": past})); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("past expiry: want 400, got %d", resp.StatusCode)
	}

	// API tokens cannot manage API tokens.
	for _, tc := range []struct{ method, url string }{
		{http.MethodGet, base},
		{http.MethodPost, base},
		{http.MethodDelete, base + "/" + idString(created["id"])},
	} {
		if resp, _ := doRequest(t, tc.method, tc.url, raw, "application/json", jsonBody(map[string]any{"name": "evil"})); resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s %s with API token: want 403, got %d", tc.method, tc.url, resp.StatusCode)
		}
	}

	// API token authenticates normal routes.
	if resp, me := doRequest(t, http.MethodGet, env.ts.URL+"/api/v1/me", raw, "", nil); resp.StatusCode != http.StatusOK || me["telegram_id"] != float64(555) {
		t.Fatalf("GET /me with API token: %d %v", resp.StatusCode, me)
	}
	tokenID := int64(created["id"].(float64))
	deadline := time.Now().Add(2 * time.Second)
	for env.tokens.lastUsed(tokenID) == nil {
		if time.Now().After(deadline) {
			t.Fatal("last_used_at was not updated")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// API tokens are rejected in the access_token query parameter.
	req, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/api/v1/me?access_token="+raw, nil)
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("query-param API token: want 401, got %v %v", resp.StatusCode, err)
	}

	// Unknown, malformed and expired tokens are rejected.
	for _, bad := range []string{domain.APITokenPrefix + strings.Repeat("0", 64), domain.APITokenPrefix + "short", "garbage"} {
		if resp, _ := doRequest(t, http.MethodGet, env.ts.URL+"/api/v1/me", bad, "", nil); resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("bad token %q: want 401, got %d", bad, resp.StatusCode)
		}
	}
	soon := env.createToken(t, map[string]any{"name": "short-lived", "expires_at": time.Now().Add(1500 * time.Millisecond).Format(time.RFC3339Nano)})
	time.Sleep(1600 * time.Millisecond)
	if resp, _ := doRequest(t, http.MethodGet, env.ts.URL+"/api/v1/me", soon["raw_token"].(string), "", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired token: want 401, got %d", resp.StatusCode)
	}

	// Revoke, then the token stops working.
	url := base + "/" + idString(created["id"])
	if resp, _ := doRequest(t, http.MethodDelete, url, env.jwt, "", nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke: want 204, got %d", resp.StatusCode)
	}
	if resp, _ := doRequest(t, http.MethodDelete, url, env.jwt, "", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("revoke twice: want 404, got %d", resp.StatusCode)
	}
	if resp, _ := doRequest(t, http.MethodGet, env.ts.URL+"/api/v1/me", raw, "", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked token: want 401, got %d", resp.StatusCode)
	}

	// Another user's JWT cannot revoke this user's token.
	other := env.createToken(t, map[string]any{"name": "mine"})
	otherJWT, _, _ := auth.NewTokenIssuer("test-secret").Issue(2, 777)
	if resp, _ := doRequest(t, http.MethodDelete, base+"/"+idString(other["id"]), otherJWT, "", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user revoke: want 404, got %d", resp.StatusCode)
	}
}

func TestAPITokenWithoutUseCaseIsRejected(t *testing.T) {
	server, _, _, _ := newTestServer(t)
	ts := httptest.NewServer(server.Handler())
	defer ts.Close()
	if resp, _ := doRequest(t, http.MethodGet, ts.URL+"/api/v1/clients", domain.APITokenPrefix+strings.Repeat("a", 64), "", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("want 401 when API tokens are disabled, got %d", resp.StatusCode)
	}
}

// TestAPITokenParityFlow drives the bot-equivalent content → media →
// publishing pipeline end-to-end with only an API token.
func TestAPITokenParityFlow(t *testing.T) {
	env := newParityServer(t)
	raw := env.createToken(t, map[string]any{"name": "integration"})["raw_token"].(string)
	api := env.ts.URL + "/api/v1"

	resp, client := doRequest(t, http.MethodPost, api+"/clients", raw, "application/json",
		jsonBody(map[string]string{"name": "Acme", "material": "coffee", "goals": "growth", "platform": "instagram", "language": "en"}))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create client: %d %v", resp.StatusCode, client)
	}
	clientID := idString(client["id"])

	resp, post := doRequest(t, http.MethodPost, api+"/posts", raw, "application/json",
		jsonBody(map[string]any{"client_id": client["id"], "variation_index": 0, "caption": "Hello", "hashtags": []string{"#a"}, "image_prompt": "a cup"}))
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		t.Fatalf("create post: %d %v", resp.StatusCode, post)
	}
	postID := idString(post["id"])

	// Publishing / scheduling without credentials → 422.
	if resp, out := doRequest(t, http.MethodPost, api+"/posts/"+postID+"/publish", raw, "application/json", jsonBody(map[string]string{"platform": "instagram"})); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("publish without creds: want 422, got %d %v", resp.StatusCode, out)
	}
	if resp, _ := doRequest(t, http.MethodPost, api+"/posts/"+postID+"/publish", raw, "application/json", jsonBody(map[string]string{"platform": "tiktok"})); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("tiktok publish without creds: want 422, got %d", resp.StatusCode)
	}
	future := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	if resp, _ := doRequest(t, http.MethodPost, api+"/posts/"+postID+"/schedule", raw, "application/json", jsonBody(map[string]string{"scheduled_at": future})); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("schedule without creds: want 422, got %d", resp.StatusCode)
	}
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	if resp, _ := doRequest(t, http.MethodPost, api+"/posts/"+postID+"/schedule", raw, "application/json", jsonBody(map[string]string{"scheduled_at": past})); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("schedule in the past: want 400, got %d", resp.StatusCode)
	}

	if resp, out := doRequest(t, http.MethodPut, api+"/clients/"+clientID+"/instagram", raw, "application/json", jsonBody(map[string]string{"account_id": "17841400000000000", "access_token": "EAAG"})); resp.StatusCode != http.StatusOK {
		t.Fatalf("connect instagram: %d %v", resp.StatusCode, out)
	}
	// Credentials but no media → still 422.
	if resp, _ := doRequest(t, http.MethodPost, api+"/posts/"+postID+"/schedule", raw, "application/json", jsonBody(map[string]string{"scheduled_at": future})); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("schedule without media: want 422, got %d", resp.StatusCode)
	}

	// Async image generation + polling + keep.
	resp, img := doRequest(t, http.MethodPost, api+"/images", raw, "application/json", jsonBody(map[string]any{"client_id": client["id"], "prompt": "a cup", "variation_index": 0}))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("generate image: %d %v", resp.StatusCode, img)
	}
	imgID := idString(img["id"])
	cached := waitForStatus(t, api+"/images/"+imgID, raw, domain.ImageStatusCached)
	mediaURL, _ := cached["url"].(string)
	if mediaURL == "" || strings.Contains(mediaURL, "access_token") || strings.Contains(mediaURL, raw) {
		t.Fatalf("media url must not embed API token: %q", mediaURL)
	}
	if resp, _ := doRequest(t, http.MethodPost, api+"/images/"+imgID+"/keep", raw, "application/json", jsonBody(map[string]any{"post_draft_id": post["id"]})); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("keep image: want 204, got %d", resp.StatusCode)
	}

	// Media streaming with the Authorization header.
	req, _ := http.NewRequest(http.MethodGet, env.ts.URL+mediaURL, nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	mresp, err := http.DefaultClient.Do(req)
	if err != nil || mresp.StatusCode != http.StatusOK {
		t.Fatalf("stream image: %v %v", mresp.StatusCode, err)
	}
	mresp.Body.Close()

	// Async video generation from the kept image + polling + keep.
	resp, vid := doRequest(t, http.MethodPost, api+"/videos", raw, "application/json", jsonBody(map[string]any{"image_id": img["id"]}))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("generate video: %d %v", resp.StatusCode, vid)
	}
	vidID := idString(vid["id"])
	waitForStatus(t, api+"/videos/"+vidID, raw, domain.VideoStatusCached)
	if resp, _ := doRequest(t, http.MethodPost, api+"/videos/"+vidID+"/keep", raw, "application/json", jsonBody(map[string]any{"post_draft_id": post["id"]})); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("keep video: want 204, got %d", resp.StatusCode)
	}

	// Schedule now succeeds and notifies the token owner's Telegram chat.
	if resp, out := doRequest(t, http.MethodPost, api+"/posts/"+postID+"/schedule", raw, "application/json", jsonBody(map[string]string{"scheduled_at": future})); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("schedule: want 204, got %d %v", resp.StatusCode, out)
	}
	if env.jobs.calls != 1 || env.drafts.chatID != 555 {
		t.Fatalf("expected 1 job for chat 555, got %d jobs chat %d", env.jobs.calls, env.drafts.chatID)
	}

	if resp, out := doRequest(t, http.MethodPost, api+"/posts/"+postID+"/publish", raw, "application/json", jsonBody(map[string]string{"platform": "instagram"})); resp.StatusCode != http.StatusOK || out["media_id"] != "ig_media_1" {
		t.Fatalf("publish: %d %v", resp.StatusCode, out)
	}
	if resp, _ := doRequest(t, http.MethodPost, api+"/posts/"+postID+"/publish", raw, "application/json", jsonBody(map[string]string{"platform": "instagram"})); resp.StatusCode != http.StatusConflict {
		t.Fatalf("publish twice: want 409, got %d", resp.StatusCode)
	}
}

func TestEditImageEndpoint(t *testing.T) {
	env := newParityServer(t)
	raw := env.createToken(t, map[string]any{"name": "edits"})["raw_token"].(string)
	api := env.ts.URL + "/api/v1"
	_, client := doRequest(t, http.MethodPost, api+"/clients", raw, "application/json",
		jsonBody(map[string]string{"name": "Acme", "material": "m", "goals": "g", "platform": "instagram", "language": "en"}))

	// JSON with base64 + data URI.
	b64 := base64.StdEncoding.EncodeToString(testPNG)
	resp, out := doRequest(t, http.MethodPost, api+"/images/edit", raw, "application/json", jsonBody(map[string]any{
		"client_id": client["id"], "prompt": "combine", "images_base64": []string{b64, "data:image/png;base64," + b64},
	}))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("edit json: %d %v", resp.StatusCode, out)
	}
	waitForStatus(t, api+"/images/"+idString(out["id"]), raw, domain.ImageStatusCached)

	// Multipart with a single file.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("client_id", idString(client["id"]))
	_ = mw.WriteField("prompt", "make it blue")
	fw, _ := mw.CreateFormFile("image", "photo.png")
	_, _ = fw.Write(testPNG)
	_ = mw.Close()
	resp, out = doRequest(t, http.MethodPost, api+"/images/edit", raw, mw.FormDataContentType(), &buf)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("edit multipart: %d %v", resp.StatusCode, out)
	}
	waitForStatus(t, api+"/images/"+idString(out["id"]), raw, domain.ImageStatusCached)

	env.imgProv.mu.Lock()
	calls := env.imgProv.editCalls
	env.imgProv.mu.Unlock()
	if len(calls) != 2 || len(calls[0].Images) != 2 || len(calls[1].Images) != 1 || calls[1].Images[0].Filename != "photo.png" {
		t.Fatalf("unexpected edit calls: %+v", calls)
	}

	// Validation.
	for name, body := range map[string]map[string]any{
		"no images":  {"client_id": client["id"], "prompt": "x"},
		"no prompt":  {"client_id": client["id"], "images_base64": []string{b64}},
		"not image":  {"client_id": client["id"], "prompt": "x", "images_base64": []string{base64.StdEncoding.EncodeToString([]byte("hello"))}},
		"too many":   {"client_id": client["id"], "prompt": "x", "images_base64": []string{b64, b64, b64, b64, b64, b64}},
		"bad base64": {"client_id": client["id"], "prompt": "x", "images_base64": []string{"!!!"}},
	} {
		if resp, _ := doRequest(t, http.MethodPost, api+"/images/edit", raw, "application/json", jsonBody(body)); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: want 400, got %d", name, resp.StatusCode)
		}
	}
	if resp, _ := doRequest(t, http.MethodPost, api+"/images/edit", raw, "application/json", jsonBody(map[string]any{"client_id": 999, "prompt": "x", "images_base64": []string{b64}})); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown client: want 404, got %d", resp.StatusCode)
	}
}

func TestUploadPostMediaEndpoint(t *testing.T) {
	env := newParityServer(t)
	raw := env.createToken(t, map[string]any{"name": "uploads"})["raw_token"].(string)
	api := env.ts.URL + "/api/v1"
	_, client := doRequest(t, http.MethodPost, api+"/clients", raw, "application/json",
		jsonBody(map[string]string{"name": "Acme", "material": "m", "goals": "g", "platform": "instagram", "language": "en"}))
	_, post := doRequest(t, http.MethodPost, api+"/posts", raw, "application/json",
		jsonBody(map[string]any{"client_id": client["id"], "variation_index": 0, "caption": "c", "hashtags": []string{}, "image_prompt": "p"}))
	postID := idString(post["id"])

	resp, out := doRequest(t, http.MethodPost, api+"/posts/"+postID+"/media", raw, "application/json", jsonBody(map[string]string{"file_base64": base64.StdEncoding.EncodeToString(testPNG)}))
	if resp.StatusCode != http.StatusCreated || out["kind"] != "image" {
		t.Fatalf("upload image: %d %v", resp.StatusCode, out)
	}
	img := out["image"].(map[string]any)
	if img["provider"] != ports.MediaProviderUserUpload || img["status"] != domain.ImageStatusSaved {
		t.Fatalf("unexpected uploaded image: %v", img)
	}
	stored, _ := env.images.FindByID(context.Background(), int64(img["id"].(float64)))
	if stored.PostDraftID == nil || idString(float64(*stored.PostDraftID)) != postID {
		t.Fatalf("uploaded image not attached to draft: %+v", stored)
	}
	if data, err := os.ReadFile(stored.FilePath); err != nil || !bytes.Equal(data, testPNG) {
		t.Fatalf("uploaded image not stored: %v", err)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "clip.mp4")
	_, _ = fw.Write(testMP4)
	_ = mw.Close()
	resp, out = doRequest(t, http.MethodPost, api+"/posts/"+postID+"/media", raw, mw.FormDataContentType(), &buf)
	if resp.StatusCode != http.StatusCreated || out["kind"] != "video" {
		t.Fatalf("upload video: %d %v", resp.StatusCode, out)
	}

	if resp, _ := doRequest(t, http.MethodPost, api+"/posts/"+postID+"/media", raw, "application/json", jsonBody(map[string]string{"file_base64": base64.StdEncoding.EncodeToString([]byte("plain text"))})); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unsupported type: want 400, got %d", resp.StatusCode)
	}
	if resp, _ := doRequest(t, http.MethodPost, api+"/posts/999/media", raw, "application/json", jsonBody(map[string]string{"file_base64": base64.StdEncoding.EncodeToString(testPNG)})); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown post: want 404, got %d", resp.StatusCode)
	}
}

// TestScheduleTikTokOnlyClient checks that schedule pre-flight matches the
// publish worker, which falls back to TikTok for TikTok-only clients and
// accepts image-only drafts.
func TestScheduleTikTokOnlyClient(t *testing.T) {
	env := newParityServer(t)
	raw := env.createToken(t, map[string]any{"name": "tiktok"})["raw_token"].(string)
	api := env.ts.URL + "/api/v1"
	_, client := doRequest(t, http.MethodPost, api+"/clients", raw, "application/json",
		jsonBody(map[string]string{"name": "Acme", "material": "m", "goals": "g", "platform": "tiktok", "language": "en"}))
	_, post := doRequest(t, http.MethodPost, api+"/posts", raw, "application/json",
		jsonBody(map[string]any{"client_id": client["id"], "variation_index": 0, "caption": "c", "hashtags": []string{}, "image_prompt": "p"}))
	postID := idString(post["id"])
	if resp, out := doRequest(t, http.MethodPost, api+"/posts/"+postID+"/media", raw, "application/json", jsonBody(map[string]string{"file_base64": base64.StdEncoding.EncodeToString(testPNG)})); resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload: %d %v", resp.StatusCode, out)
	}

	openID, token := "open_1", "tt_token"
	c := env.clients.byID[int64(client["id"].(float64))]
	c.TikTokOpenID, c.TikTokAccessToken = &openID, &token

	future := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	if resp, out := doRequest(t, http.MethodPost, api+"/posts/"+postID+"/schedule", raw, "application/json", jsonBody(map[string]string{"scheduled_at": future})); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("schedule tiktok-only: want 204, got %d %v", resp.StatusCode, out)
	}
	// Immediate TikTok publishing still requires a video.
	if resp, _ := doRequest(t, http.MethodPost, api+"/posts/"+postID+"/publish", raw, "application/json", jsonBody(map[string]string{"platform": "tiktok"})); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("tiktok publish without video: want 422, got %d", resp.StatusCode)
	}
}
