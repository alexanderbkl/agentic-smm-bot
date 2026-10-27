// Package tiktokoauth implements TikTok Login Kit's OAuth 2.0
// authorization-code flow for connecting a client's TikTok account: it
// builds the authorization link the bot sends to the user, handles the
// redirect callback (exchanging the code for open_id + tokens and storing
// them), and refreshes expired access tokens before publishing.
package tiktokoauth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

const (
	defaultAuthURL  = "https://www.tiktok.com/v2/auth/authorize/"
	defaultTokenURL = "https://open.tiktokapis.com/v2/oauth/token/"

	// Scopes requested during authorization: user.info.basic identifies
	// the account, video.publish allows Content Posting API direct posts.
	scopes = "user.info.basic,video.publish"

	// stateTTL bounds how long an authorization link stays valid.
	stateTTL = 30 * time.Minute

	// refreshLeeway refreshes an access token this long before it expires.
	refreshLeeway = 5 * time.Minute
)

// ErrInvalidState is returned when the OAuth "state" is malformed,
// tampered with, or expired.
var ErrInvalidState = errors.New("invalid or expired oauth state")

// Store is the persistence the OAuth service needs; satisfied by
// postgres.ClientRepository.
type Store interface {
	FindByID(ctx context.Context, id int64) (*domain.Client, error)
	UpdateTikTokOAuthTokens(ctx context.Context, id int64, tokens domain.TikTokTokens) error
}

// Config holds the TikTok developer app credentials.
type Config struct {
	ClientKey    string
	ClientSecret string
	RedirectURI  string
	// StateSecret signs the OAuth "state" parameter (HMAC-SHA256).
	StateSecret string
	// WebReturnURL is the web UI origin (WEB_UI_BASE_URL). When set,
	// authorizations started from the web UI redirect back to it after the
	// callback instead of rendering the "return to Telegram" page.
	WebReturnURL string
}

// Service performs TikTok OAuth operations.
type Service struct {
	cfg        Config
	store      Store
	httpClient *http.Client
	authURL    string
	tokenURL   string
	now        func() time.Time
}

// NewService builds a Service. store may be nil if only AuthURL is used.
func NewService(cfg Config, store Store) *Service {
	return &Service{
		cfg:        cfg,
		store:      store,
		httpClient: &http.Client{Timeout: 30 * time.Second},
		authURL:    defaultAuthURL,
		tokenURL:   defaultTokenURL,
		now:        time.Now,
	}
}

// Enabled reports whether all settings required for the OAuth flow are set.
func (s *Service) Enabled() bool {
	return s != nil && s.cfg.ClientKey != "" && s.cfg.ClientSecret != "" &&
		s.cfg.RedirectURI != "" && s.cfg.StateSecret != ""
}

// SourceWeb marks an authorization started from the web UI.
const SourceWeb = "web"

// State is the decoded payload of the OAuth state parameter.
type State struct {
	ClientID int64
	ChatID   int64
	Lang     string
	// Source is "" for Telegram-initiated links, SourceWeb for the web UI.
	Source string
}

func (s *Service) sign(payload string) string {
	mac := hmac.New(sha256.New, []byte(s.cfg.StateSecret))
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// EncodeState builds a signed, expiring state value binding the
// authorization to a client and the Telegram chat to notify.
func (s *Service) EncodeState(st State) string {
	payload := fmt.Sprintf("%d|%d|%s|%d", st.ClientID, st.ChatID, st.Lang, s.now().Add(stateTTL).Unix())
	if st.Source != "" {
		payload += "|" + st.Source
	}
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + s.sign(payload)
}

// DecodeState verifies and decodes a value produced by EncodeState.
func (s *Service) DecodeState(raw string) (State, error) {
	encoded, sig, ok := strings.Cut(raw, ".")
	if !ok {
		return State{}, ErrInvalidState
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return State{}, ErrInvalidState
	}
	payload := string(payloadBytes)
	if !hmac.Equal([]byte(sig), []byte(s.sign(payload))) {
		return State{}, ErrInvalidState
	}
	parts := strings.Split(payload, "|")
	if len(parts) != 4 && len(parts) != 5 {
		return State{}, ErrInvalidState
	}
	clientID, err1 := strconv.ParseInt(parts[0], 10, 64)
	chatID, err2 := strconv.ParseInt(parts[1], 10, 64)
	exp, err3 := strconv.ParseInt(parts[3], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || s.now().Unix() > exp {
		return State{}, ErrInvalidState
	}
	st := State{ClientID: clientID, ChatID: chatID, Lang: parts[2]}
	if len(parts) == 5 {
		st.Source = parts[4]
	}
	return st, nil
}

// LinkFor builds the authorization URL for connecting clientID, notifying
// chatID (in lang) when done.
func (s *Service) LinkFor(clientID, chatID int64, lang string) string {
	return s.AuthorizationURL(State{ClientID: clientID, ChatID: chatID, Lang: lang})
}

// WebLinkFor is LinkFor for authorizations started from the web UI: the
// callback redirects back to WebReturnURL (when configured) and the chat is
// still notified.
func (s *Service) WebLinkFor(clientID, chatID int64, lang string) string {
	return s.AuthorizationURL(State{ClientID: clientID, ChatID: chatID, Lang: lang, Source: SourceWeb})
}

// AuthorizationURL returns the TikTok consent URL the account owner must
// open (logged in as the TikTok account to connect).
func (s *Service) AuthorizationURL(st State) string {
	q := url.Values{}
	q.Set("client_key", s.cfg.ClientKey)
	q.Set("scope", scopes)
	q.Set("response_type", "code")
	q.Set("redirect_uri", s.cfg.RedirectURI)
	q.Set("state", s.EncodeState(st))
	return s.authURL + "?" + q.Encode()
}

type tokenResponse struct {
	OpenID           string `json:"open_id"`
	AccessToken      string `json:"access_token"`
	ExpiresIn        int64  `json:"expires_in"`
	RefreshToken     string `json:"refresh_token"`
	RefreshExpiresIn int64  `json:"refresh_expires_in"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

func (s *Service) requestTokens(ctx context.Context, form url.Values) (domain.TikTokTokens, error) {
	form.Set("client_key", s.cfg.ClientKey)
	form.Set("client_secret", s.cfg.ClientSecret)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return domain.TikTokTokens{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cache-Control", "no-cache")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return domain.TikTokTokens{}, fmt.Errorf("tiktok token request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return domain.TikTokTokens{}, fmt.Errorf("read tiktok token response: %w", err)
	}

	var out tokenResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return domain.TikTokTokens{}, fmt.Errorf("decode tiktok token response (status %d): %w", resp.StatusCode, err)
	}
	if out.Error != "" {
		return domain.TikTokTokens{}, fmt.Errorf("tiktok token endpoint returned %s: %s", out.Error, out.ErrorDescription)
	}
	if out.AccessToken == "" || out.OpenID == "" {
		return domain.TikTokTokens{}, fmt.Errorf("tiktok token response missing access_token/open_id (status %d)", resp.StatusCode)
	}

	now := s.now()
	return domain.TikTokTokens{
		OpenID:                out.OpenID,
		AccessToken:           out.AccessToken,
		AccessTokenExpiresAt:  now.Add(time.Duration(out.ExpiresIn) * time.Second),
		RefreshToken:          out.RefreshToken,
		RefreshTokenExpiresAt: now.Add(time.Duration(out.RefreshExpiresIn) * time.Second),
	}, nil
}

// Exchange trades an authorization code for open_id and tokens.
func (s *Service) Exchange(ctx context.Context, code string) (domain.TikTokTokens, error) {
	form := url.Values{}
	form.Set("code", code)
	form.Set("grant_type", "authorization_code")
	form.Set("redirect_uri", s.cfg.RedirectURI)
	return s.requestTokens(ctx, form)
}

func (s *Service) refresh(ctx context.Context, refreshToken string) (domain.TikTokTokens, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	return s.requestTokens(ctx, form)
}

// NeedsRefresh reports whether the client's access token is expired (or
// about to) and an OAuth refresh token is available to renew it.
func (s *Service) NeedsRefresh(client *domain.Client) bool {
	if client == nil || client.TikTokRefreshToken == nil || *client.TikTokRefreshToken == "" ||
		client.TikTokTokenExpiresAt == nil {
		return false
	}
	return s.now().Add(refreshLeeway).After(*client.TikTokTokenExpiresAt)
}

// RefreshClient renews the client's access token using its refresh token,
// persists the result and updates client in place. It is a no-op when no
// refresh is needed.
func (s *Service) RefreshClient(ctx context.Context, client *domain.Client) error {
	if !s.Enabled() || s.store == nil || !s.NeedsRefresh(client) {
		return nil
	}
	if client.TikTokRefreshTokenExpiresAt != nil && s.now().After(*client.TikTokRefreshTokenExpiresAt) {
		return errors.New("tiktok refresh token expired: reconnect the TikTok account")
	}
	tokens, err := s.refresh(ctx, *client.TikTokRefreshToken)
	if err != nil {
		return err
	}
	// TikTok may omit a new refresh token; keep the old one in that case.
	if tokens.RefreshToken == "" {
		tokens.RefreshToken = *client.TikTokRefreshToken
		if client.TikTokRefreshTokenExpiresAt != nil {
			tokens.RefreshTokenExpiresAt = *client.TikTokRefreshTokenExpiresAt
		}
	}
	if err := s.store.UpdateTikTokOAuthTokens(ctx, client.ID, tokens); err != nil {
		return err
	}
	client.TikTokOpenID = &tokens.OpenID
	client.TikTokAccessToken = &tokens.AccessToken
	client.TikTokTokenExpiresAt = &tokens.AccessTokenExpiresAt
	client.TikTokRefreshToken = &tokens.RefreshToken
	client.TikTokRefreshTokenExpiresAt = &tokens.RefreshTokenExpiresAt
	return nil
}

// Notifier is called after a callback finishes so the user can be told in
// Telegram whether the connection worked.
type Notifier func(st State, success bool)

// CallbackHandler serves the OAuth redirect URI: it validates state,
// exchanges the code, stores the tokens for the client, notifies the
// chat and renders a small HTML page for the browser.
func (s *Service) CallbackHandler(notify Notifier) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		st, err := s.DecodeState(q.Get("state"))
		if err != nil {
			renderPage(w, http.StatusBadRequest, "Link expired or invalid", "Please go back and tap “Connect TikTok” again.")
			return
		}

		finish := func(status int, title, msg string, success bool) {
			if notify != nil {
				notify(st, success)
			}
			if target := s.webReturnTarget(st, success); target != "" {
				http.Redirect(w, r, target, http.StatusSeeOther)
				return
			}
			renderPage(w, status, title, msg)
		}

		if errCode := q.Get("error"); errCode != "" || q.Get("code") == "" {
			finish(http.StatusBadRequest, "TikTok authorization was not completed", "You can close this page and try again from Telegram.", false)
			return
		}

		fail := func(status int) {
			finish(status, "Could not connect TikTok", "Something went wrong. Please go back to Telegram and try again.", false)
		}

		if _, err := s.store.FindByID(r.Context(), st.ClientID); err != nil {
			fail(http.StatusNotFound)
			return
		}
		tokens, err := s.Exchange(r.Context(), q.Get("code"))
		if err != nil {
			fail(http.StatusBadGateway)
			return
		}
		if err := s.store.UpdateTikTokOAuthTokens(r.Context(), st.ClientID, tokens); err != nil {
			fail(http.StatusInternalServerError)
			return
		}
		finish(http.StatusOK, "TikTok connected ✅", "You can close this page and return to Telegram.", true)
	})
}

// webReturnTarget is the web UI URL to send the browser back to after a
// web-initiated authorization, or "" to render the static page instead.
func (s *Service) webReturnTarget(st State, success bool) string {
	base := strings.TrimRight(strings.TrimSpace(s.cfg.WebReturnURL), "/")
	if st.Source != SourceWeb || base == "" {
		return ""
	}
	result := "failed"
	if success {
		result = "connected"
	}
	q := url.Values{}
	q.Set("tiktok", result)
	q.Set("client_id", strconv.FormatInt(st.ClientID, 10))
	return base + "/?" + q.Encode()
}

func renderPage(w http.ResponseWriter, status int, title, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintf(w, "<!doctype html><html><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>%s</title></head><body style=\"font-family:sans-serif;text-align:center;margin-top:20vh\"><h2>%s</h2><p>%s</p></body></html>",
		title, title, msg)
}
