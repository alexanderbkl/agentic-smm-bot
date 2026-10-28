package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

type createAPITokenRequest struct {
	Name      string     `json:"name"`
	ExpiresAt *time.Time `json:"expires_at"`
}

type apiTokenDTO struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	ExpiresAt  *time.Time `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

// createAPITokenResponse is the only response that ever carries RawToken.
type createAPITokenResponse struct {
	apiTokenDTO
	RawToken string `json:"raw_token"`
}

type apiTokenListResponse struct {
	Tokens []apiTokenDTO `json:"tokens"`
}

func toAPITokenDTO(t domain.APIToken) apiTokenDTO {
	return apiTokenDTO{
		ID:         t.ID,
		Name:       t.Name,
		Prefix:     t.Prefix,
		ExpiresAt:  t.ExpiresAt,
		LastUsedAt: t.LastUsedAt,
		CreatedAt:  t.CreatedAt,
	}
}

func (s *Server) requireAPITokens(w http.ResponseWriter) bool {
	if s.apiTokens == nil {
		writeError(w, http.StatusNotImplemented, "API tokens are not enabled on this server")
		return false
	}
	return true
}

func (s *Server) handleCreateAPIToken(w http.ResponseWriter, r *http.Request, userID int64) {
	if !s.requireAPITokens(w) {
		return
	}
	var req createAPITokenRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	created, err := s.apiTokens.GenerateToken(r.Context(), userID, req.Name, req.ExpiresAt)
	if err != nil {
		writeError(w, statusForAPITokenErr(err), err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, createAPITokenResponse{
		apiTokenDTO: toAPITokenDTO(created.Token),
		RawToken:    created.RawToken,
	})
}

func (s *Server) handleListAPITokens(w http.ResponseWriter, r *http.Request, userID int64) {
	if !s.requireAPITokens(w) {
		return
	}
	tokens, err := s.apiTokens.ListTokens(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]apiTokenDTO, 0, len(tokens))
	for _, t := range tokens {
		out = append(out, toAPITokenDTO(t))
	}
	writeJSON(w, http.StatusOK, apiTokenListResponse{Tokens: out})
}

func (s *Server) handleRevokeAPIToken(w http.ResponseWriter, r *http.Request, userID int64) {
	if !s.requireAPITokens(w) {
		return
	}
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid token id")
		return
	}
	if err := s.apiTokens.RevokeToken(r.Context(), userID, id); err != nil {
		writeError(w, statusForAPITokenErr(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func statusForAPITokenErr(err error) int {
	switch {
	case errors.Is(err, application.ErrInvalidInput):
		return http.StatusBadRequest
	case errors.Is(err, domain.ErrAPITokenNotFound):
		return http.StatusNotFound
	default:
		return http.StatusInternalServerError
	}
}
