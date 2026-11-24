package httpapi

import (
	"errors"
	"net/http"

	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
)

type integrationsResponse struct {
	ContactEmail         string `json:"contact_email"`
	ContactTelegram      string `json:"contact_telegram"`
	TikTokOAuthEnabled   bool   `json:"tiktok_oauth_enabled"`
	TikTokConnectPaused  bool   `json:"tiktok_connect_paused"`
	LinkedInOAuthEnabled bool   `json:"linkedin_oauth_enabled"`
	BotUsername          string `json:"bot_username"`
}

type instagramConnectRequest struct {
	AccountID   string `json:"account_id"`
	AccessToken string `json:"access_token"`
}

type tiktokAuthorizeResponse struct {
	URL string `json:"url"`
}

func (s *Server) handleGetIntegrations(w http.ResponseWriter, r *http.Request, userID int64) {
	in := s.webUseCase.GetIntegrations()
	writeJSON(w, http.StatusOK, integrationsResponse{
		ContactEmail:         in.ContactEmail,
		ContactTelegram:      in.ContactTelegram,
		TikTokOAuthEnabled:   in.TikTokOAuthEnabled,
		TikTokConnectPaused:  in.TikTokConnectPaused,
		LinkedInOAuthEnabled: in.LinkedInOAuthEnabled,
		BotUsername:          in.BotUsername,
	})
}

func (s *Server) handleConnectInstagram(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid client id")
		return
	}
	var req instagramConnectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	client, err := s.webUseCase.ConnectInstagram(r.Context(), userID, id, req.AccountID, req.AccessToken)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toClientDTO(*client))
}

func (s *Server) handleTikTokAuthorize(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid client id")
		return
	}
	link, err := s.webUseCase.TikTokAuthorizationURL(r.Context(), userID, id)
	if err != nil {
		status := statusForOwnedResourceErr(err)
		if errors.Is(err, application.ErrTikTokOAuthUnavailable) {
			status = http.StatusNotImplemented
		}
		if errors.Is(err, application.ErrTikTokConnectPaused) {
			status = http.StatusServiceUnavailable
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, tiktokAuthorizeResponse{URL: link})
}

func (s *Server) handleLinkedInAuthorize(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid client id")
		return
	}
	link, err := s.webUseCase.LinkedInAuthorizationURL(r.Context(), userID, id)
	if err != nil {
		status := statusForOwnedResourceErr(err)
		if errors.Is(err, application.ErrLinkedInOAuthUnavailable) {
			status = http.StatusNotImplemented
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, tiktokAuthorizeResponse{URL: link})
}
