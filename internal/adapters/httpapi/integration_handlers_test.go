package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/auth"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/httpapi"
	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

type fakeTikTokLinker struct{ enabled bool }

func (f fakeTikTokLinker) Enabled() bool { return f.enabled }
func (f fakeTikTokLinker) WebLinkFor(clientID, chatID int64, lang string) string {
	return fmt.Sprintf("https://tiktok.test/auth?client=%d&chat=%d&lang=%s", clientID, chatID, lang)
}

func newIntegrationServer(t *testing.T, linker application.TikTokWebAuthLinker) (*httptest.Server, *fakeClients, string) {
	t.Helper()
	users := &fakeUsers{byID: map[int64]*domain.User{
		1: {ID: 1, TelegramID: 555, PreferredLanguage: "es"},
		2: {ID: 2, TelegramID: 777},
	}}
	clients := &fakeClients{byID: map[int64]*domain.Client{
		10: {ID: 10, UserID: 1, Name: "Acme"},
		20: {ID: 20, UserID: 2, Name: "Other"},
	}}
	uc := application.NewWebUseCase(users, clients, nil, nil, map[string]ports.ImageProvider{}, nil, nil,
		map[string]ports.VideoProvider{}, nil, nil, map[string]ports.SocialPublisher{}, nil, nil,
		&fakeLoginTokens{byToken: map[string]*domain.LoginToken{}})
	uc.SetIntegrations(linker, "dev@example.com", "@devhandle")
	tokens := auth.NewTokenIssuer("test-secret")
	jwt, _, err := tokens.Issue(1, 555)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	ts := httptest.NewServer(httpapi.NewServer(uc, tokens, "").Handler())
	t.Cleanup(ts.Close)
	return ts, clients, jwt
}

func doJSON(t *testing.T, method, url, token string, body any) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, url, &buf)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestGetIntegrations(t *testing.T) {
	ts, _, token := newIntegrationServer(t, fakeTikTokLinker{enabled: true})
	resp := doJSON(t, http.MethodGet, ts.URL+"/api/v1/integrations", token, nil)
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if resp.StatusCode != http.StatusOK || body["contact_email"] != "dev@example.com" ||
		body["contact_telegram"] != "devhandle" || body["tiktok_oauth_enabled"] != true ||
		body["tiktok_connect_paused"] != false {
		t.Fatalf("status=%d body=%v", resp.StatusCode, body)
	}
}

func TestConnectInstagram(t *testing.T) {
	ts, clients, token := newIntegrationServer(t, nil)

	resp := doJSON(t, http.MethodPut, ts.URL+"/api/v1/clients/10/instagram", token,
		map[string]string{"account_id": " 17841400000000000 ", "access_token": "EAAG-token"})
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if resp.StatusCode != http.StatusOK || body["instagram_connected"] != true {
		t.Fatalf("status=%d body=%v", resp.StatusCode, body)
	}
	if got := clients.byID[10]; *got.InstagramAccountID != "17841400000000000" || *got.InstagramAccessToken != "EAAG-token" {
		t.Fatalf("credentials not stored: %+v", got)
	}
	if _, leaked := body["instagram_access_token"]; leaked {
		t.Fatal("access token must not be returned")
	}

	if resp := doJSON(t, http.MethodPut, ts.URL+"/api/v1/clients/10/instagram", token,
		map[string]string{"account_id": "@acme", "access_token": "x"}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("non-numeric account id: status=%d", resp.StatusCode)
	}
	if resp := doJSON(t, http.MethodPut, ts.URL+"/api/v1/clients/10/instagram", token,
		map[string]string{"account_id": "123"}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing token: status=%d", resp.StatusCode)
	}
	if resp := doJSON(t, http.MethodPut, ts.URL+"/api/v1/clients/20/instagram", token,
		map[string]string{"account_id": "123", "access_token": "x"}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign client: status=%d", resp.StatusCode)
	}
	if clients.byID[20].InstagramAccountID != nil {
		t.Fatal("foreign client must not be modified")
	}
}

func TestTikTokAuthorize(t *testing.T) {
	ts, _, token := newIntegrationServer(t, fakeTikTokLinker{enabled: true})
	// The app is live: a configured OAuth server hands out the authorization
	// link for the caller's own client.
	resp := doJSON(t, http.MethodPost, ts.URL+"/api/v1/clients/10/tiktok/authorize", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("authorize: status=%d", resp.StatusCode)
	}
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if url, _ := body["url"].(string); !strings.HasPrefix(url, "https://tiktok.test/auth") {
		t.Fatalf("authorize returned %v", body)
	}
	if resp := doJSON(t, http.MethodPost, ts.URL+"/api/v1/clients/20/tiktok/authorize", token, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign client: status=%d", resp.StatusCode)
	}

	disabled, _, token2 := newIntegrationServer(t, fakeTikTokLinker{enabled: false})
	if resp := doJSON(t, http.MethodPost, disabled.URL+"/api/v1/clients/10/tiktok/authorize", token2, nil); resp.StatusCode != http.StatusNotImplemented {
		t.Fatalf("disabled: status=%d", resp.StatusCode)
	}
}
