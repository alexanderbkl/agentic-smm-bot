package httpapi_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/auth"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/httpapi"
	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// pngHeader is enough for http.DetectContentType to report image/png.
var pngHeader = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

type creativeLLM struct {
	critiqueImage []byte
	critiqueText  string
	critiqueLang  string
}

func (c *creativeLLM) GeneratePostIdeas(context.Context, ports.PostIdeasRequest) (*ports.PostIdeasResponse, error) {
	return nil, errors.New("not used")
}
func (c *creativeLLM) ExplainModeration(context.Context, ports.ModerationExplanationRequest) (string, error) {
	return "", nil
}
func (c *creativeLLM) ModifyPostIdea(context.Context, string, string, string) (*ports.PostVariation, error) {
	return nil, errors.New("not used")
}
func (c *creativeLLM) GenerateMotionPrompt(context.Context, string, string, string) (string, string, error) {
	return "", "", nil
}
func (c *creativeLLM) GenerateNewsjackIdeas(_ context.Context, _, trend, _ string) (*ports.PostIdeasResponse, error) {
	resp := &ports.PostIdeasResponse{}
	for i := range resp.Variations {
		resp.Variations[i] = ports.PostVariation{Caption: trend, CaptionInstagram: "ig " + trend, CaptionTikTok: "tt " + trend, ImagePrompt: "img"}
	}
	return resp, nil
}
func (c *creativeLLM) CritiqueDraft(_ context.Context, _, text string, image []byte, lang string) (*ports.DraftCritique, error) {
	c.critiqueText, c.critiqueImage, c.critiqueLang = text, image, lang
	return &ports.DraftCritique{Text: "Too salesy."}, nil
}

// memDrafts implements only Create; other methods panic via the nil
// embedded interface if a test ever reaches them.
type memDrafts struct {
	ports.PostDraftRepository
	mu     sync.Mutex
	nextID int64
}

func (m *memDrafts) Create(_ context.Context, d *domain.PostDraft) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	d.ID = m.nextID
	return nil
}

func newCreativeServer(t *testing.T) (*httptest.Server, string, *creativeLLM) {
	t.Helper()
	users := &fakeUsers{byID: map[int64]*domain.User{1: {ID: 1, TelegramID: 555, FirstName: "Ada"}}}
	clients := &fakeClients{byID: map[int64]*domain.Client{
		10: {ID: 10, UserID: 1, Name: "Mine", Language: "en"},
		20: {ID: 20, UserID: 2, Name: "Theirs", Language: "en"},
	}}
	llm := &creativeLLM{}
	uc := application.NewWebUseCase(users, clients, llm, &memDrafts{}, map[string]ports.ImageProvider{}, nil, nil,
		map[string]ports.VideoProvider{}, nil, nil, map[string]ports.SocialPublisher{}, nil, nil, &fakeLoginTokens{byToken: map[string]*domain.LoginToken{}})
	tokens := auth.NewTokenIssuer("test-secret")
	ts := httptest.NewServer(httpapi.NewServer(uc, tokens, "").Handler())
	t.Cleanup(ts.Close)
	token, _, err := tokens.Issue(1, 555)
	if err != nil {
		t.Fatal(err)
	}
	return ts, token, llm
}

func doRequest(t *testing.T, method, url, token, contentType string, body io.Reader) (*http.Response, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, url, body)
	req.Header.Set("Authorization", "Bearer "+token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func jsonBody(v any) io.Reader {
	b, _ := json.Marshal(v)
	return bytes.NewReader(b)
}

func TestNewsjackEndpoint(t *testing.T) {
	ts, token, _ := newCreativeServer(t)
	url := ts.URL + "/api/v1/llm/newsjack-ideas"

	resp, body := doRequest(t, http.MethodPost, url, token, "application/json", jsonBody(map[string]any{"client_id": 10, "trend_input": "AI pins", "language": "en"}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %v", resp.StatusCode, body)
	}
	vars, _ := body["variations"].([]any)
	if len(vars) != 3 {
		t.Fatalf("expected 3 variations, got %v", body)
	}
	first := vars[0].(map[string]any)
	if first["caption_instagram"] != "ig AI pins" || first["caption_tiktok"] != "tt AI pins" {
		t.Fatalf("missing platform captions: %v", first)
	}

	if resp, _ := doRequest(t, http.MethodPost, url, token, "application/json", jsonBody(map[string]any{"client_id": 10, "trend_input": "  "})); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty trend: got %d", resp.StatusCode)
	}
	if resp, _ := doRequest(t, http.MethodPost, url, token, "application/json", jsonBody(map[string]any{"client_id": 20, "trend_input": "x"})); resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("foreign client: got %d", resp.StatusCode)
	}
}

func TestRoastEndpointJSONAndMultipart(t *testing.T) {
	ts, token, llm := newCreativeServer(t)
	url := ts.URL + "/api/v1/llm/roast"

	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngHeader)
	resp, body := doRequest(t, http.MethodPost, url, token, "application/json", jsonBody(map[string]any{"client_id": 10, "draft_text": "Buy now", "image_base64": dataURI, "language": "de"}))
	if resp.StatusCode != http.StatusOK || body["critique"] != "Too salesy." {
		t.Fatalf("json roast: %d %v", resp.StatusCode, body)
	}
	if !bytes.Equal(llm.critiqueImage, pngHeader) || llm.critiqueText != "Buy now" || llm.critiqueLang != "de" {
		t.Fatalf("unexpected LLM input: %q %q %q", llm.critiqueImage, llm.critiqueText, llm.critiqueLang)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("client_id", "10")
	fw, _ := mw.CreateFormFile("image", "draft.png")
	_, _ = fw.Write(pngHeader)
	_ = mw.Close()
	resp, body = doRequest(t, http.MethodPost, url, token, mw.FormDataContentType(), &buf)
	if resp.StatusCode != http.StatusOK || !bytes.Equal(llm.critiqueImage, pngHeader) || llm.critiqueText != "" {
		t.Fatalf("multipart roast: %d %v", resp.StatusCode, body)
	}

	// Non-image uploads and empty drafts are rejected.
	buf.Reset()
	mw = multipart.NewWriter(&buf)
	_ = mw.WriteField("client_id", "10")
	fw, _ = mw.CreateFormFile("image", "evil.png")
	_, _ = fw.Write([]byte("<html>not an image</html>"))
	_ = mw.Close()
	if resp, _ := doRequest(t, http.MethodPost, url, token, mw.FormDataContentType(), &buf); resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("non-image upload: got %d", resp.StatusCode)
	}
	if resp, _ := doRequest(t, http.MethodPost, url, token, "application/json", jsonBody(map[string]any{"client_id": 10})); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty draft: got %d", resp.StatusCode)
	}
}

func TestBulkPlanEndpoints(t *testing.T) {
	ts, token, _ := newCreativeServer(t)

	resp, body := doRequest(t, http.MethodPost, ts.URL+"/api/v1/posts/bulk-plan", token, "application/json", jsonBody(map[string]any{"client_id": 10, "count": 99}))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad count: %d %v", resp.StatusCode, body)
	}
	resp, body = doRequest(t, http.MethodPost, ts.URL+"/api/v1/posts/bulk-plan", token, "application/json", jsonBody(map[string]any{"client_id": 10, "theme": "Spring", "with_images": false}))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("start: %d %v", resp.StatusCode, body)
	}
	jobID, _ := body["job_id"].(string)
	if jobID == "" || !strings.HasSuffix(resp.Header.Get("Location"), jobID) {
		t.Fatalf("missing job id/location: %v %q", body, resp.Header.Get("Location"))
	}
	if resp, _ := doRequest(t, http.MethodGet, ts.URL+"/api/v1/posts/bulk-plan/"+jobID, token, "", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("poll: %d", resp.StatusCode)
	}
	if resp, _ := doRequest(t, http.MethodGet, ts.URL+"/api/v1/posts/bulk-plan/unknown", token, "", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown job: %d", resp.StatusCode)
	}
}

func TestSettingsEndpoints(t *testing.T) {
	ts, token, _ := newCreativeServer(t)

	resp, body := doRequest(t, http.MethodGet, ts.URL+"/api/v1/settings/options", token, "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("options: %d", resp.StatusCode)
	}
	if langs, _ := body["languages"].([]any); len(langs) != 4 {
		t.Fatalf("expected 4 languages, got %v", body["languages"])
	}

	resp, body = doRequest(t, http.MethodGet, ts.URL+"/api/v1/me", token, "", nil)
	if resp.StatusCode != http.StatusOK || body["timezone"] != "UTC" || body["preferred_language"] == nil {
		t.Fatalf("me: %d %v", resp.StatusCode, body)
	}

	for _, bad := range []map[string]any{{}, {"timezone": "Nowhere/City"}, {"preferred_language": "xx"}} {
		if resp, _ := doRequest(t, http.MethodPut, ts.URL+"/api/v1/me/settings", token, "application/json", jsonBody(bad)); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%v: expected 400, got %d", bad, resp.StatusCode)
		}
	}
	resp, body = doRequest(t, http.MethodPut, ts.URL+"/api/v1/me/settings", token, "application/json", jsonBody(map[string]any{"preferred_language": "es"}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update: %d %v", resp.StatusCode, body)
	}
}
