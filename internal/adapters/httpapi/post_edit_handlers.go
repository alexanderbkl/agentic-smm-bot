package httpapi

import (
	"errors"
	"net/http"

	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
)

// --- Post editing --------------------------------------------------------

func (s *Server) handleUpdatePost(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid post id")
		return
	}
	var req updateDraftTextRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	draft, err := s.webUseCase.UpdateDraftText(r.Context(), userID, id, application.DraftTextInput{
		Caption:          req.Caption,
		CaptionInstagram: req.CaptionInstagram,
		CaptionTikTok:    req.CaptionTikTok,
		CaptionLinkedIn:  req.CaptionLinkedIn,
		Hashtags:         req.Hashtags,
	})
	if err != nil {
		writeError(w, statusForPostEditErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toPostDraftDTO(*draft))
}

func (s *Server) handleRewritePostText(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid post id")
		return
	}
	var req rewriteDraftTextRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	draft, err := s.webUseCase.RewriteDraftText(r.Context(), userID, id, req.Instructions, firstNonEmpty(req.Model, req.Provider))
	if err != nil {
		writeError(w, statusForPostEditErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toPostDraftDTO(*draft))
}

func (s *Server) handleRegeneratePostMedia(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid post id")
		return
	}
	var req regenerateMediaRequest
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	img, err := s.webUseCase.RegenerateDraftMedia(r.Context(), userID, id, firstNonEmpty(req.Model, req.Provider))
	if err != nil {
		writeError(w, statusForPostEditErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, s.imageDTO(r, *img))
}

func statusForPostEditErr(err error) int {
	if errors.Is(err, application.ErrPostAlreadyPublished) {
		return http.StatusConflict
	}
	return statusForOwnedResourceErr(err)
}
