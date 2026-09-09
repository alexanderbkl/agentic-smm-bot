package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/auth"
)

type contextKey string

const claimsContextKey contextKey = "httpapi.claims"

// authedHandler is an http.HandlerFunc that additionally receives the
// authenticated request's userID (users.id, from the JWT's user_id claim).
type authedHandler func(w http.ResponseWriter, r *http.Request, userID int64)

// auth wraps next so it only runs once a valid JWT has been found either in
// the "Authorization: ******" header, or in an "access_token" query
// parameter (used by <img>/<video> src attributes, which cannot set custom
// headers) — see handleMediaImage/handleMediaVideo.
func (s *Server) auth(next authedHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenString := bearerToken(r)
		if tokenString == "" {
			writeError(w, http.StatusUnauthorized, "missing bearer token")
			return
		}

		claims, err := s.tokens.Verify(tokenString)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "invalid or expired token")
			return
		}

		ctx := context.WithValue(r.Context(), claimsContextKey, claims)
		next(w, r.WithContext(ctx), claims.UserID)
	})
}

func bearerToken(r *http.Request) string {
	if h := r.Header.Get("Authorization"); h != "" {
		if after, ok := strings.CutPrefix(h, "Bearer "); ok {
			return strings.TrimSpace(after)
		}
	}
	return strings.TrimSpace(r.URL.Query().Get("access_token"))
}

// claimsFromContext returns the auth.Claims stashed by auth() for the
// current request, or nil if called outside an authenticated handler.
func claimsFromContext(ctx context.Context) *auth.Claims {
	claims, _ := ctx.Value(claimsContextKey).(*auth.Claims)
	return claims
}
