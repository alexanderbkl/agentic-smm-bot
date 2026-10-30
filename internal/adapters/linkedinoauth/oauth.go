// Package linkedinoauth implements LinkedIn's 3-legged OAuth 2.0
// authorization-code flow (Sign In with LinkedIn using OpenID Connect plus
// Share on LinkedIn) for connecting a client's LinkedIn profile: it builds
// the authorization link, handles the redirect callback (exchanging the
// code for an access token, resolving the member's URN and storing both)
// and renders/redirects the result.
//
// LinkedIn does not issue refresh tokens to standard apps: access tokens
// last ~60 days, after which the member must reconnect.
package linkedinoauth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

const (
	defaultAuthURL     = "https://www.linkedin.com/oauth/v2/authorization"
	defaultTokenURL    = "https://www.linkedin.com/oauth/v2/accessToken"
	defaultUserInfoURL = "https://api.linkedin.com/v2/userinfo"

	// scopes requested during authorization: openid/profile/email identify
	// the member (OpenID Connect), w_member_social allows posting.
	scopes = "openid profile email w_member_social"

	// personURNPrefix prefixes the OpenID "sub" claim to form the author
	// URN expected by the Posts API.
	personURNPrefix = "urn:li:person:"

	// stateTTL bounds how long an authorization link stays valid.
	stateTTL = 30 * time.Minute

	// defaultTokenTTL is assumed when the token response omits expires_in.
	defaultTokenTTL = 60 * 24 * time.Hour
)

// ErrInvalidState is returned when the OAuth "state" is malformed,
// tampered with, or expired.
var ErrInvalidState = errors.New("invalid or expired oauth state")

// Store is the persistence the OAuth service needs; satisfied by
// postgres.ClientRepository.
type Store interface {
	FindByID(ctx context.Context, id int64) (*domain.Client, error)
	UpdateLinkedInCredentials(ctx context.Context, id int64, personURN string, accessToken string, expiresAt *time.Time) error
}

// Config holds the LinkedIn developer app credentials.
type Config struct {
	ClientID     string
	ClientSecret string
	RedirectURI  string
	// StateSecret signs the OAuth "state" parameter (HMAC-SHA256).
	StateSecret string
	// WebReturnURL is the web UI origin (WEB_UI_BASE_URL). When set,
	// authorizations started from the web UI redirect back to it after the
	// callback instead of rendering the "return to Telegram" page.
	WebReturnURL string
}

// Service performs LinkedIn OAuth operations.
type Service struct {
	cfg         Config
	store       Store
	httpClient  *http.Client
	authURL     string
	tokenURL    string
	userInfoURL string
	now         func() time.Time
}

// NewService builds a Service. store may be nil if only AuthorizationURL
// is used.
func NewService(cfg Config, store Store) *Service {
	return &Service{
		cfg:         cfg,
		store:       store,
		httpClient:  &http.Client{Timeout: 30 * time.Second},
		authURL:     defaultAuthURL,
		tokenURL:    defaultTokenURL,
		userInfoURL: defaultUserInfoURL,
		now:         time.Now,
	}
}

// Enabled reports whether all settings required for the OAuth flow are set.
func (s *Service) Enabled() bool {
	return s != nil && s.cfg.ClientID != "" && s.cfg.ClientSecret != "" &&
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

// EncodeState builds a signed, expiring (30 minutes) state value binding
// the authorization to a client and the Telegram chat to notify.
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

// AuthorizationURL returns the LinkedIn consent URL the member must open.
func (s *Service) AuthorizationURL(st State) string {
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", s.cfg.ClientID)
	q.Set("redirect_uri", s.cfg.RedirectURI)
	q.Set("scope", scopes)
	q.Set("state", s.EncodeState(st))
	// LinkedIn expects scope separators as %20; url.Values encodes spaces
	// as "+" (literal pluses are already escaped as %2B).
	return s.authURL + "?" + strings.ReplaceAll(q.Encode(), "+", "%20")
}

type tokenResponse struct {
	AccessToken      string `json:"access_token"`
	ExpiresIn        int64  `json:"expires_in"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

// Exchange trades an authorization code for an access token and resolves
// the member's person URN from the OpenID userinfo endpoint.
func (s *Service) Exchange(ctx context.Context, code string) (domain.LinkedInTokens, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("client_id", s.cfg.ClientID)
	form.Set("client_secret", s.cfg.ClientSecret)
	form.Set("redirect_uri", s.cfg.RedirectURI)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return domain.LinkedInTokens{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	body, status, err := s.do(req)
	if err != nil {
		return domain.LinkedInTokens{}, fmt.Errorf("linkedin token request failed: %w", err)
	}
	var out tokenResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return domain.LinkedInTokens{}, fmt.Errorf("decode linkedin token response (status %d): %w", status, err)
	}
	if out.Error != "" {
		return domain.LinkedInTokens{}, fmt.Errorf("linkedin token endpoint returned %s: %s", out.Error, out.ErrorDescription)
	}
	if out.AccessToken == "" {
		return domain.LinkedInTokens{}, fmt.Errorf("linkedin token response missing access_token (status %d)", status)
	}

	ttl := defaultTokenTTL
	if out.ExpiresIn > 0 {
		ttl = time.Duration(out.ExpiresIn) * time.Second
	}

	sub, err := s.FetchSubject(ctx, out.AccessToken)
	if err != nil {
		return domain.LinkedInTokens{}, err
	}
	return domain.LinkedInTokens{
		PersonURN:            personURNPrefix + sub,
		AccessToken:          out.AccessToken,
		AccessTokenExpiresAt: s.now().Add(ttl),
	}, nil
}

// FetchSubject calls GET /v2/userinfo and returns the member's "sub"
// claim, which forms the urn:li:person:{sub} author URN.
func (s *Service) FetchSubject(ctx context.Context, accessToken string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.userInfoURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	body, status, err := s.do(req)
	if err != nil {
		return "", fmt.Errorf("linkedin userinfo request failed: %w", err)
	}
	if status >= 300 {
		return "", fmt.Errorf("linkedin userinfo returned status %d: %s", status, string(body))
	}
	var out struct {
		Sub string `json:"sub"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("decode linkedin userinfo response: %w", err)
	}
	if out.Sub == "" {
		return "", errors.New("linkedin userinfo response missing sub")
	}
	return out.Sub, nil
}

func (s *Service) do(req *http.Request) ([]byte, int, error) {
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("read response: %w", err)
	}
	return body, resp.StatusCode, nil
}

// Notifier is called after a callback finishes so the user can be told in
// Telegram whether the connection worked.
type Notifier func(st State, success bool)

// CallbackHandler serves the OAuth redirect URI: it validates state,
// exchanges the code, stores the credentials for the client, notifies the
// chat and either redirects back to the web UI or renders a small HTML
// page for the browser.
func (s *Service) CallbackHandler(notify Notifier) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		st, err := s.DecodeState(q.Get("state"))
		if err != nil {
			renderPage(w, http.StatusBadRequest, "Link expired or invalid", "Please go back and tap “Connect LinkedIn” again.")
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

		if q.Get("error") != "" || q.Get("code") == "" {
			finish(http.StatusBadRequest, "LinkedIn authorization was not completed", "You can close this page and try again from Telegram.", false)
			return
		}

		fail := func(status int) {
			finish(status, "Could not connect LinkedIn", "Something went wrong. Please go back to Telegram and try again.", false)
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
		expiresAt := tokens.AccessTokenExpiresAt
		if err := s.store.UpdateLinkedInCredentials(r.Context(), st.ClientID, tokens.PersonURN, tokens.AccessToken, &expiresAt); err != nil {
			fail(http.StatusInternalServerError)
			return
		}
		finish(http.StatusOK, "LinkedIn connected ✅", "You can close this page and return to Telegram.", true)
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
	q.Set("linkedin", result)
	q.Set("client_id", strconv.FormatInt(st.ClientID, 10))
	return base + "/?" + q.Encode()
}

func renderPage(w http.ResponseWriter, status int, title, msg string) {
	title, msg = html.EscapeString(title), html.EscapeString(msg)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintf(w, "<!doctype html><html><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>%s</title></head><body style=\"font-family:sans-serif;text-align:center;margin-top:20vh\"><h2>%s</h2><p>%s</p></body></html>",
		title, title, msg)
}
