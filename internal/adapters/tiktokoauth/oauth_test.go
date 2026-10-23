package tiktokoauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

type fakeStore struct {
	saved map[int64]domain.TikTokTokens
}

func (f *fakeStore) FindByID(ctx context.Context, id int64) (*domain.Client, error) {
	return &domain.Client{ID: id}, nil
}

func (f *fakeStore) UpdateTikTokOAuthTokens(ctx context.Context, id int64, t domain.TikTokTokens) error {
	f.saved[id] = t
	return nil
}

func newTestService(t *testing.T, tokenHandler http.HandlerFunc) (*Service, *fakeStore) {
	t.Helper()
	ts := httptest.NewServer(tokenHandler)
	t.Cleanup(ts.Close)
	store := &fakeStore{saved: map[int64]domain.TikTokTokens{}}
	s := NewService(Config{ClientKey: "ck", ClientSecret: "cs", RedirectURI: "https://x.test/cb", StateSecret: "secret"}, store)
	s.tokenURL = ts.URL
	return s, store
}

func TestStateRoundTripAndTamper(t *testing.T) {
	s, _ := newTestService(t, nil)
	raw := s.EncodeState(State{ClientID: 7, ChatID: 42, Lang: "es"})
	st, err := s.DecodeState(raw)
	if err != nil || st.ClientID != 7 || st.ChatID != 42 || st.Lang != "es" {
		t.Fatalf("decode = %+v, %v", st, err)
	}
	if _, err := s.DecodeState(raw + "x"); err == nil {
		t.Fatal("expected tampered state to fail")
	}
	s.now = func() time.Time { return time.Now().Add(time.Hour) }
	if _, err := s.DecodeState(raw); err == nil {
		t.Fatal("expected expired state to fail")
	}
}

func TestAuthorizationURL(t *testing.T) {
	s, _ := newTestService(t, nil)
	u, _ := url.Parse(s.LinkFor(1, 2, "en"))
	q := u.Query()
	if q.Get("client_key") != "ck" || q.Get("response_type") != "code" || q.Get("redirect_uri") != "https://x.test/cb" || q.Get("state") == "" {
		t.Fatalf("unexpected url %s", u)
	}
}

func TestCallbackStoresTokens(t *testing.T) {
	s, store := newTestService(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("code") != "abc" || r.Form.Get("grant_type") != "authorization_code" {
			t.Errorf("bad form %v", r.Form)
		}
		w.Write([]byte(`{"open_id":"oid","access_token":"at","expires_in":86400,"refresh_token":"rt","refresh_expires_in":31536000}`))
	})
	var ok bool
	h := s.CallbackHandler(func(st State, success bool) { ok = success })
	req := httptest.NewRequest("GET", "/oauth/tiktok/callback?code=abc&state="+url.QueryEscape(s.EncodeState(State{ClientID: 5, ChatID: 9, Lang: "en"})), nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !ok {
		t.Fatalf("code=%d ok=%v", rec.Code, ok)
	}
	if got := store.saved[5]; got.OpenID != "oid" || got.RefreshToken != "rt" {
		t.Fatalf("saved %+v", got)
	}
}

func TestCallbackRejectsBadState(t *testing.T) {
	s, _ := newTestService(t, nil)
	rec := httptest.NewRecorder()
	s.CallbackHandler(nil).ServeHTTP(rec, httptest.NewRequest("GET", "/cb?code=abc&state=bad", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code=%d", rec.Code)
	}
}

func TestRefreshClient(t *testing.T) {
	s, store := newTestService(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "old" {
			t.Errorf("bad form %v", r.Form)
		}
		w.Write([]byte(`{"open_id":"oid","access_token":"new","expires_in":86400,"refresh_token":"newr","refresh_expires_in":100}`))
	})
	old, oid := "old", "oid"
	exp := time.Now().Add(-time.Minute)
	c := &domain.Client{ID: 3, TikTokOpenID: &oid, TikTokAccessToken: &oid, TikTokRefreshToken: &old, TikTokTokenExpiresAt: &exp}
	if err := s.RefreshClient(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if *c.TikTokAccessToken != "new" || store.saved[3].AccessToken != "new" {
		t.Fatalf("not refreshed: %v", *c.TikTokAccessToken)
	}
	// Not expired: no-op.
	if s.NeedsRefresh(c) {
		t.Fatal("should not need refresh")
	}
}
