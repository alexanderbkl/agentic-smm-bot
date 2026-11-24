package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/auth"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/httpapi"
	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// --- minimal in-memory fakes -------------------------------------------

type fakeUsers struct {
	byID map[int64]*domain.User
}

func (f *fakeUsers) FindByTelegramID(ctx context.Context, telegramID int64) (*domain.User, error) {
	for _, u := range f.byID {
		if u.TelegramID == telegramID {
			return u, nil
		}
	}
	return nil, domain.ErrUserNotFound
}
func (f *fakeUsers) FindByID(ctx context.Context, id int64) (*domain.User, error) {
	u, ok := f.byID[id]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	return u, nil
}
func (f *fakeUsers) Create(ctx context.Context, user *domain.User) error { return nil }
func (f *fakeUsers) UpdateLastSeen(ctx context.Context, id int64) error  { return nil }
func (f *fakeUsers) SetAcquisitionSource(ctx context.Context, id int64, source string) error {
	return nil
}
func (f *fakeUsers) UpdateLanguage(ctx context.Context, id int64, language string) error {
	return nil
}

type fakeLoginTokens struct {
	byToken map[string]*domain.LoginToken
}

func (f *fakeLoginTokens) Create(ctx context.Context, token *domain.LoginToken) error {
	token.ID = int64(len(f.byToken) + 1)
	f.byToken[token.Token] = token
	return nil
}
func (f *fakeLoginTokens) FindByToken(ctx context.Context, token string) (*domain.LoginToken, error) {
	t, ok := f.byToken[token]
	if !ok {
		return nil, domain.ErrLoginTokenNotFound
	}
	return t, nil
}
func (f *fakeLoginTokens) MarkUsed(ctx context.Context, id int64) error {
	for _, t := range f.byToken {
		if t.ID == id {
			now := time.Now()
			t.UsedAt = &now
		}
	}
	return nil
}

type fakeClients struct {
	byID   map[int64]*domain.Client
	nextID int64
}

func (f *fakeClients) Create(ctx context.Context, client *domain.Client) error {
	f.nextID++
	client.ID = f.nextID
	client.CreatedAt = time.Now()
	f.byID[client.ID] = client
	return nil
}
func (f *fakeClients) FindByID(ctx context.Context, id int64) (*domain.Client, error) {
	c, ok := f.byID[id]
	if !ok {
		return nil, domain.ErrClientNotFound
	}
	return c, nil
}
func (f *fakeClients) ListByUserID(ctx context.Context, userID int64) ([]domain.Client, error) {
	var out []domain.Client
	for _, c := range f.byID {
		if c.UserID == userID {
			out = append(out, *c)
		}
	}
	return out, nil
}
func (f *fakeClients) Update(ctx context.Context, client *domain.Client) error {
	f.byID[client.ID] = client
	return nil
}
func (f *fakeClients) Delete(ctx context.Context, id int64) error {
	delete(f.byID, id)
	return nil
}
func (f *fakeClients) UpdateInstagramCredentials(ctx context.Context, id int64, accountID, accessToken string, expiresAt *time.Time) error {
	c, ok := f.byID[id]
	if !ok {
		return domain.ErrClientNotFound
	}
	c.InstagramAccountID = &accountID
	c.InstagramAccessToken = &accessToken
	c.InstagramTokenExpiresAt = expiresAt
	return nil
}
func (f *fakeClients) UpdateTikTokCredentials(ctx context.Context, id int64, openID, accessToken string, expiresAt *time.Time) error {
	return nil
}
func (f *fakeClients) UpdateLinkedInCredentials(ctx context.Context, id int64, personURN, accessToken string, expiresAt *time.Time) error {
	return nil
}

func newTestServer(t *testing.T) (*httpapi.Server, *fakeUsers, *fakeClients, *fakeLoginTokens) {
	t.Helper()
	users := &fakeUsers{byID: map[int64]*domain.User{
		1: {ID: 1, TelegramID: 555, FirstName: "Ada"},
	}}
	clients := &fakeClients{byID: map[int64]*domain.Client{}}
	loginTokens := &fakeLoginTokens{byToken: map[string]*domain.LoginToken{}}

	webUseCase := application.NewWebUseCase(
		users,
		clients,
		nil, // LLMProvider
		nil, // PostDraftRepository
		map[string]ports.ImageProvider{},
		nil, // GeneratedImageRepository
		nil, // imagestore.Store
		map[string]ports.VideoProvider{},
		nil, // GeneratedVideoRepository
		nil, // imagestore.Store
		map[string]ports.SocialPublisher{},
		nil, // ObjectStorage
		nil, // JobEnqueuer
		loginTokens,
	)

	tokens := auth.NewTokenIssuer("test-secret")
	server := httpapi.NewServer(webUseCase, tokens, "")
	return server, users, clients, loginTokens
}

func TestAuthExchangeAndAuthenticatedRequest(t *testing.T) {
	server, _, clients, loginTokens := newTestServer(t)
	ts := httptest.NewServer(server.Handler())
	defer ts.Close()

	loginToken := &domain.LoginToken{
		Token:     "one-time-token",
		UserID:    1,
		ExpiresAt: time.Now().Add(10 * time.Minute),
	}
	if err := loginTokens.Create(context.Background(), loginToken); err != nil {
		t.Fatalf("create login token: %v", err)
	}

	body, _ := json.Marshal(map[string]string{"token": "one-time-token"})
	resp, err := http.Post(ts.URL+"/api/v1/auth/exchange", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("post exchange: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	var exchangeResp struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&exchangeResp); err != nil {
		t.Fatalf("decode exchange response: %v", err)
	}
	if exchangeResp.AccessToken == "" {
		t.Fatal("expected non-empty access_token")
	}

	// Redeeming the same token again must fail (single-use).
	resp2, err := http.Post(ts.URL+"/api/v1/auth/exchange", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("post exchange again: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for reused token, got %d", resp2.StatusCode)
	}

	// Unauthenticated request to a protected route is rejected.
	unauthedReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/clients", nil)
	unauthedResp, err := http.DefaultClient.Do(unauthedReq)
	if err != nil {
		t.Fatalf("get clients unauthenticated: %v", err)
	}
	defer unauthedResp.Body.Close()
	if unauthedResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", unauthedResp.StatusCode)
	}

	// Create a client, then list it back with the issued token.
	createBody, _ := json.Marshal(map[string]string{
		"name": "Acme Co", "material": "coffee", "goals": "awareness", "platform": "instagram", "language": "en",
	})
	createReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/clients", bytes.NewReader(createBody))
	createReq.Header.Set("Authorization", "Bearer "+exchangeResp.AccessToken)
	createResp, err := http.DefaultClient.Do(createReq)
	if err != nil {
		t.Fatalf("create client: %v", err)
	}
	defer createResp.Body.Close()
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating client, got %d", createResp.StatusCode)
	}
	if len(clients.byID) != 1 {
		t.Fatalf("expected 1 client stored, got %d", len(clients.byID))
	}

	listReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/clients", nil)
	listReq.Header.Set("Authorization", "Bearer "+exchangeResp.AccessToken)
	listResp, err := http.DefaultClient.Do(listReq)
	if err != nil {
		t.Fatalf("list clients: %v", err)
	}
	defer listResp.Body.Close()
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 listing clients, got %d", listResp.StatusCode)
	}
	var listBody struct {
		Clients []struct {
			Name string `json:"name"`
		} `json:"clients"`
	}
	if err := json.NewDecoder(listResp.Body).Decode(&listBody); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if len(listBody.Clients) != 1 || listBody.Clients[0].Name != "Acme Co" {
		t.Fatalf("unexpected clients list: %+v", listBody.Clients)
	}
}

func TestAuthExchangeInvalidToken(t *testing.T) {
	server, _, _, _ := newTestServer(t)
	ts := httptest.NewServer(server.Handler())
	defer ts.Close()

	body, _ := json.Marshal(map[string]string{"token": "does-not-exist"})
	resp, err := http.Post(ts.URL+"/api/v1/auth/exchange", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("post exchange: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}
}
