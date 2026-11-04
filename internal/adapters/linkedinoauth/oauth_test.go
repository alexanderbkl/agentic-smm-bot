package linkedinoauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

type savedCreds struct {
	urn, token string
	expires    *time.Time
}

type fakeStore struct {
	saved map[int64]savedCreds
}

func (f *fakeStore) FindByID(ctx context.Context, id int64) (*domain.Client, error) {
	return &domain.Client{ID: id}, nil
}

func (f *fakeStore) UpdateLinkedInCredentials(ctx context.Context, id int64, urn, token string, exp *time.Time) error {
	f.saved[id] = savedCreds{urn, token, exp}
	return nil
}

func newTestService(t *testing.T, tokenHandler http.HandlerFunc) (*Service, *fakeStore) {
	t.Helper()
	mux := http.NewServeMux()
	if tokenHandler != nil {
		mux.HandleFunc("/token", tokenHandler)
	}
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer at" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"sub":"abc123","name":"Jane"}`))
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	store := &fakeStore{saved: map[int64]savedCreds{}}
	s := NewService(Config{ClientID: "cid", ClientSecret: "cs", RedirectURI: "https://x.test/cb", StateSecret: "secret"}, store)
	s.tokenURL = ts.URL + "/token"
	s.userInfoURL = ts.URL + "/userinfo"
	return s, store
}

func tokenOK(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("code") != "abc" || r.Form.Get("grant_type") != "authorization_code" ||
			r.Form.Get("client_id") != "cid" || r.Form.Get("client_secret") != "cs" {
			t.Errorf("bad form %v", r.Form)
		}
		w.Write([]byte(`{"access_token":"at","expires_in":5184000,"scope":"openid"}`))
	}
}

func TestStateRoundTripAndTamper(t *testing.T) {
	s, _ := newTestService(t, nil)
	raw := s.EncodeState(State{ClientID: 7, ChatID: 42, Lang: "es", Source: SourceWeb})
	st, err := s.DecodeState(raw)
	if err != nil || st.ClientID != 7 || st.ChatID != 42 || st.Lang != "es" || st.Source != SourceWeb {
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
	link := s.LinkFor(1, 2, "en")
	if !strings.Contains(link, "scope=openid%20profile%20email%20w_member_social") {
		t.Fatalf("scope not %%20-encoded: %s", link)
	}
	u, _ := url.Parse(link)
	q := u.Query()
	if q.Get("client_id") != "cid" || q.Get("response_type") != "code" || q.Get("redirect_uri") != "https://x.test/cb" ||
		q.Get("scope") != "openid profile email w_member_social" || q.Get("state") == "" {
		t.Fatalf("unexpected url %s", u)
	}
}

func TestCallbackStoresCredentials(t *testing.T) {
	s, store := newTestService(t, tokenOK(t))
	var ok bool
	h := s.CallbackHandler(func(st State, success bool) { ok = success })
	req := httptest.NewRequest("GET", "/oauth/linkedin/callback?code=abc&state="+url.QueryEscape(s.EncodeState(State{ClientID: 5, ChatID: 9, Lang: "en"})), nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !ok {
		t.Fatalf("code=%d ok=%v", rec.Code, ok)
	}
	got := store.saved[5]
	if got.urn != "urn:li:person:abc123" || got.token != "at" || got.expires == nil || time.Until(*got.expires) < 59*24*time.Hour {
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

func TestCallbackTokenErrorNotifiesFailure(t *testing.T) {
	s, store := newTestService(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":"invalid_request","error_description":"bad code"}`))
	})
	notified, success := false, true
	h := s.CallbackHandler(func(st State, ok bool) { notified, success = true, ok })
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/cb?code=abc&state="+url.QueryEscape(s.EncodeState(State{ClientID: 5, ChatID: 9})), nil))
	if rec.Code != http.StatusBadGateway || !notified || success || len(store.saved) != 0 {
		t.Fatalf("code=%d notified=%v success=%v saved=%v", rec.Code, notified, success, store.saved)
	}
}

func TestCallbackRedirectsWebAuthorizationsBackToWebUI(t *testing.T) {
	s, store := newTestService(t, tokenOK(t))
	s.cfg.WebReturnURL = "https://app.test/"
	h := s.CallbackHandler(nil)

	u, _ := url.Parse(s.WebLinkFor(5, 9, "en"))
	state := url.QueryEscape(u.Query().Get("state"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/cb?code=abc&state="+state, nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "https://app.test/?client_id=5&linkedin=connected" {
		t.Fatalf("code=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	if store.saved[5].urn != "urn:li:person:abc123" {
		t.Fatalf("credentials not saved: %+v", store.saved[5])
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/cb?error=user_cancelled_login&state="+state, nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "https://app.test/?client_id=5&linkedin=failed" {
		t.Fatalf("denied: code=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
}
