package httpapi

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/auth"
	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

type contextKey string

const (
	claimsContextKey     contextKey = "httpapi.claims"
	authMethodContextKey contextKey = "httpapi.auth_method"
)

// authMethod records how the current request was authenticated.
type authMethod string

const (
	authMethodJWT      authMethod = "jwt"
	authMethodAPIToken authMethod = "api_token"
)

// lastUsedUpdateTimeout bounds the background last_used_at write.
const lastUsedUpdateTimeout = 5 * time.Second

// authedHandler is an http.HandlerFunc that additionally receives the
// authenticated request's userID (users.id).
type authedHandler func(w http.ResponseWriter, r *http.Request, userID int64)

// auth wraps next so it only runs once the request carries valid
// credentials, either:
//   - a web session JWT (issued by POST /api/v1/auth/exchange) in the
//     "Authorization: Bearer" header or an "access_token" query parameter
//     (used by <img>/<video> src attributes, which cannot set headers), or
//   - a personal API token (domain.APITokenPrefix + hex) in the
//     "Authorization: Bearer" header only, so long-lived secrets never end
//     up in URLs, proxy logs or browser history.
//
// Either way the resolved user is injected into the request context as
// *auth.Claims, so every handler behaves identically for both.
func (s *Server) auth(next authedHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenString, fromHeader := bearerToken(r)
		if tokenString == "" {
			writeError(w, http.StatusUnauthorized, "missing bearer token")
			return
		}

		if strings.HasPrefix(tokenString, domain.APITokenPrefix) {
			s.authAPIToken(w, r, tokenString, fromHeader, next)
			return
		}

		claims, err := s.tokens.Verify(tokenString)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		serveAuthed(w, r, next, claims, authMethodJWT)
	})
}

func (s *Server) authAPIToken(w http.ResponseWriter, r *http.Request, raw string, fromHeader bool, next authedHandler) {
	if !fromHeader {
		writeError(w, http.StatusUnauthorized, "API tokens must be sent in the Authorization header")
		return
	}
	if s.apiTokens == nil {
		writeError(w, http.StatusUnauthorized, "invalid or expired token")
		return
	}

	principal, err := s.apiTokens.ValidateToken(r.Context(), raw)
	if err != nil {
		if application.IsAPITokenAuthError(err) {
			writeError(w, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		log.Printf("httpapi: validate api token: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to validate token")
		return
	}

	token := principal.Token
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), lastUsedUpdateTimeout)
		defer cancel()
		if err := s.apiTokens.TouchLastUsed(ctx, &token); err != nil {
			log.Printf("httpapi: update api token %d last_used_at: %v", token.ID, err)
		}
	}()

	claims := &auth.Claims{UserID: principal.UserID, TelegramID: principal.TelegramID}
	serveAuthed(w, r, next, claims, authMethodAPIToken)
}

func serveAuthed(w http.ResponseWriter, r *http.Request, next authedHandler, claims *auth.Claims, method authMethod) {
	ctx := context.WithValue(r.Context(), claimsContextKey, claims)
	ctx = context.WithValue(ctx, authMethodContextKey, method)
	next(w, r.WithContext(ctx), claims.UserID)
}

// sessionOnly restricts next to requests authenticated with a web session
// JWT. Used for API token management so a leaked API token cannot mint new
// tokens or revoke others.
func sessionOnly(next authedHandler) authedHandler {
	return func(w http.ResponseWriter, r *http.Request, userID int64) {
		if m, _ := r.Context().Value(authMethodContextKey).(authMethod); m != authMethodJWT {
			writeError(w, http.StatusForbidden, "API tokens can only be managed from a web session")
			return
		}
		next(w, r, userID)
	}
}

// bearerToken returns the request's credential and whether it came from
// the Authorization header (as opposed to the access_token query param).
func bearerToken(r *http.Request) (token string, fromHeader bool) {
	if h := r.Header.Get("Authorization"); h != "" {
		if after, ok := strings.CutPrefix(h, "Bearer "); ok {
			return strings.TrimSpace(after), true
		}
	}
	return strings.TrimSpace(r.URL.Query().Get("access_token")), false
}

// claimsFromContext returns the auth.Claims stashed by auth() for the
// current request, or nil if called outside an authenticated handler.
func claimsFromContext(ctx context.Context) *auth.Claims {
	claims, _ := ctx.Value(claimsContextKey).(*auth.Claims)
	return claims
}
