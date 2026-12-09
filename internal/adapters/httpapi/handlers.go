package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/auth"
	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// --- Auth ------------------------------------------------------------

func (s *Server) handleAuthExchange(w http.ResponseWriter, r *http.Request) {
	var req authExchangeRequest
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.Token) == "" {
		writeError(w, http.StatusBadRequest, "token is required")
		return
	}

	user, err := s.webUseCase.ExchangeLoginToken(r.Context(), req.Token)
	if err != nil {
		writeError(w, statusForLoginTokenErr(err), err.Error())
		return
	}

	accessToken, expiresAt, err := s.tokens.Issue(user.ID, user.TelegramID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to issue access token")
		return
	}

	writeJSON(w, http.StatusOK, authExchangeResponse{AccessToken: accessToken, ExpiresAt: expiresAt})
}

// handleAuthTelegram signs a user in from a Telegram Login Widget payload.
// Only users who already started the bot can sign in.
func (s *Server) handleAuthTelegram(w http.ResponseWriter, r *http.Request) {
	if s.telegramBotToken == "" {
		writeError(w, http.StatusNotImplemented, "telegram login is not configured")
		return
	}

	var raw map[string]any
	if err := decodeJSON(r, &raw); err != nil || len(raw) == 0 {
		writeError(w, http.StatusBadRequest, "telegram login data is required")
		return
	}
	fields := make(map[string]string, len(raw))
	for k, v := range raw {
		switch val := v.(type) {
		case string:
			fields[k] = val
		case float64:
			fields[k] = strconv.FormatInt(int64(val), 10)
		case bool:
			fields[k] = strconv.FormatBool(val)
		default:
			writeError(w, http.StatusBadRequest, "invalid telegram login data")
			return
		}
	}

	telegramID, err := auth.VerifyTelegramWidget(s.telegramBotToken, fields, time.Now())
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}

	user, err := s.webUseCase.FindUserByTelegramID(r.Context(), telegramID)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			writeError(w, http.StatusUnauthorized, "no account found: open the Telegram bot and press Start first")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to look up user")
		return
	}

	accessToken, expiresAt, err := s.tokens.Issue(user.ID, user.TelegramID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to issue access token")
		return
	}
	writeJSON(w, http.StatusOK, authExchangeResponse{AccessToken: accessToken, ExpiresAt: expiresAt})
}

func statusForLoginTokenErr(err error) int {
	switch {
	case errors.Is(err, domain.ErrLoginTokenNotFound):
		return http.StatusUnauthorized
	case errors.Is(err, domain.ErrLoginTokenExpired), errors.Is(err, domain.ErrLoginTokenUsed):
		return http.StatusUnauthorized
	case errors.Is(err, application.ErrForbidden):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

// --- Clients -----------------------------------------------------------

func (s *Server) handleListClients(w http.ResponseWriter, r *http.Request, userID int64) {
	clients, err := s.webUseCase.ListClients(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, clientListResponse{Clients: toClientDTOs(clients)})
}

func (s *Server) handleCreateClient(w http.ResponseWriter, r *http.Request, userID int64) {
	var req clientRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	client, err := s.webUseCase.CreateClient(r.Context(), userID, req.toInput())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, toClientDTO(*client))
}

func (s *Server) handleGetClient(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid client id")
		return
	}
	client, err := s.webUseCase.GetClient(r.Context(), userID, id)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toClientDTO(*client))
}

func (s *Server) handleUpdateClient(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid client id")
		return
	}
	var req clientRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	client, err := s.webUseCase.UpdateClient(r.Context(), userID, id, req.toInput())
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toClientDTO(*client))
}

func (s *Server) handleDeleteClient(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid client id")
		return
	}
	if err := s.webUseCase.DeleteClient(r.Context(), userID, id); err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- LLM content engine -------------------------------------------------

func (s *Server) handlePostIdeas(w http.ResponseWriter, r *http.Request, userID int64) {
	var req postIdeasRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.Topic) == "" {
		writeError(w, http.StatusBadRequest, "topic is required")
		return
	}

	variations, sessionID, err := s.webUseCase.GeneratePostIdeasSession(r.Context(), userID, req.ClientID, req.Topic, req.Language, firstNonEmpty(req.Model, req.Provider))
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}

	resp := postIdeasResponse{SessionID: sessionID}
	for i, v := range variations {
		resp.Variations[i] = toPostVariationDTO(v)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleModifyPostIdea(w http.ResponseWriter, r *http.Request, userID int64) {
	var req modifyPostIdeaRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.OriginalText) == "" || strings.TrimSpace(req.Instructions) == "" {
		writeError(w, http.StatusBadRequest, "original_text and instructions are required")
		return
	}

	updated, err := s.webUseCase.ModifyPostIdeaInSession(r.Context(), userID, req.ClientID, req.SessionID, req.VariationIndex, req.OriginalText, req.Instructions, firstNonEmpty(req.Model, req.Provider))
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, modifyPostIdeaResponse{Variation: toPostVariationDTO(*updated)})
}

// --- Post drafts ---------------------------------------------------------

func (s *Server) handleListPosts(w http.ResponseWriter, r *http.Request, userID int64) {
	clientID, err := queryID(r, "client_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "client_id query parameter is required")
		return
	}
	posts, err := s.webUseCase.ListPostsWithMedia(r.Context(), userID, clientID)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	out := make([]postDraftDTO, 0, len(posts))
	for _, p := range posts {
		dto := toPostDraftDTO(p.Draft)
		for _, img := range p.Images {
			dto.Images = append(dto.Images, s.imageDTO(r, img))
		}
		for _, vid := range p.Videos {
			dto.Videos = append(dto.Videos, s.videoDTO(r, vid))
		}
		out = append(out, dto)
	}
	writeJSON(w, http.StatusOK, postListResponse{Posts: out})
}

func (s *Server) handleCreatePost(w http.ResponseWriter, r *http.Request, userID int64) {
	var req createPostRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	variation := ports.PostVariation{
		Caption:          req.Caption,
		CaptionInstagram: req.CaptionInstagram,
		CaptionTikTok:    req.CaptionTikTok,
		CaptionLinkedIn:  req.CaptionLinkedIn,
		Hashtags:         req.Hashtags,
		ImagePrompt:      req.ImagePrompt,
		CostUSD:          req.CostUSD,
	}
	draft, err := s.webUseCase.SaveDraft(r.Context(), userID, req.ClientID, req.VariationIndex, variation)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	s.webUseCase.CompleteContentSession(r.Context(), userID, req.ClientID, req.SessionID)
	writeJSON(w, http.StatusCreated, toPostDraftDTO(*draft))
}

func (s *Server) handleGetPost(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid post id")
		return
	}
	draft, err := s.webUseCase.GetDraft(r.Context(), userID, id)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toPostDraftDTO(*draft))
}

func (s *Server) handleDeletePost(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid post id")
		return
	}
	if err := s.webUseCase.DeleteDraft(r.Context(), userID, id); err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePublishPost(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid post id")
		return
	}
	var req publishRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	mediaID, private, err := s.webUseCase.PublishDraft(r.Context(), userID, id, req.Platform)
	if err != nil {
		writeError(w, statusForPublishErr(err), err.Error())
		return
	}
	// `private` means the post exists but only the author can see it (TikTok
	// keeps unaudited apps on SELF_ONLY). Additive field: old clients ignore it.
	writeJSON(w, http.StatusOK, publishResponse{MediaID: mediaID, Private: private})
}

func (s *Server) handleSchedulePost(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid post id")
		return
	}
	var req scheduleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	claims := claimsFromContext(r.Context())
	chatID := userID
	if claims != nil {
		chatID = claims.TelegramID
	}

	if err := s.webUseCase.ScheduleDraft(r.Context(), userID, id, req.ScheduledAt, chatID); err != nil {
		writeError(w, statusForPublishErr(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Images ----------------------------------------------------------

func (s *Server) handleGenerateImage(w http.ResponseWriter, r *http.Request, userID int64) {
	var req generateImageRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	img, err := s.webUseCase.GenerateImage(r.Context(), userID, req.ClientID, req.Prompt, req.VariationIndex, req.Language, firstNonEmpty(req.Model, req.Provider), req.Standalone)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, s.imageDTO(r, *img))
}

func (s *Server) handleListImages(w http.ResponseWriter, r *http.Request, userID int64) {
	clientID, err := queryID(r, "client_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "client_id query parameter is required")
		return
	}
	images, err := s.webUseCase.ListImages(r.Context(), userID, clientID)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	out := make([]mediaDTO, 0, len(images))
	for _, img := range images {
		out = append(out, s.imageDTO(r, img))
	}
	writeJSON(w, http.StatusOK, imageListResponse{Images: out})
}

func (s *Server) handleGetImage(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid image id")
		return
	}
	img, err := s.webUseCase.GetImage(r.Context(), userID, id)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.imageDTO(r, *img))
}

func (s *Server) handleKeepImage(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid image id")
		return
	}
	var req keepRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.webUseCase.KeepImage(r.Context(), userID, id, req.PostDraftID); err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDiscardImage(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid image id")
		return
	}
	if err := s.webUseCase.DiscardImage(r.Context(), userID, id); err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Videos ------------------------------------------------------------

func (s *Server) handleGenerateVideo(w http.ResponseWriter, r *http.Request, userID int64) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBodyBytes)
	req, source, err := parseGenerateVideoRequest(r)
	if err != nil {
		writeParseError(w, err, "source file must be at most 50 MB")
		return
	}
	vid, err := s.webUseCase.GenerateVideo(r.Context(), application.VideoGenerationInput{
		UserID:          userID,
		ImageID:         req.ImageID,
		ClientID:        req.ClientID,
		Prompt:          req.Prompt,
		NegativePrompt:  req.NegativePrompt,
		Language:        req.Language,
		Model:           firstNonEmpty(req.Model, req.Provider),
		DurationSeconds: req.DurationSeconds,
		Standalone:      req.Standalone,
		Source:          source,
		SourceIsVideo:   req.SourceType == "video",
	})
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, s.videoDTO(r, *vid))
}

func (s *Server) handleListVideos(w http.ResponseWriter, r *http.Request, userID int64) {
	clientID, err := queryID(r, "client_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "client_id query parameter is required")
		return
	}
	videos, err := s.webUseCase.ListVideos(r.Context(), userID, clientID)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	out := make([]mediaDTO, 0, len(videos))
	for _, vid := range videos {
		out = append(out, s.videoDTO(r, vid))
	}
	writeJSON(w, http.StatusOK, videoListResponse{Videos: out})
}

func (s *Server) handleGetVideo(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid video id")
		return
	}
	vid, err := s.webUseCase.GetVideo(r.Context(), userID, id)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.videoDTO(r, *vid))
}

func (s *Server) handleKeepVideo(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid video id")
		return
	}
	var req keepRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.webUseCase.KeepVideo(r.Context(), userID, id, req.PostDraftID); err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDiscardVideo(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid video id")
		return
	}
	if err := s.webUseCase.DiscardVideo(r.Context(), userID, id); err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Media streaming -----------------------------------------------------

func (s *Server) handleMediaImage(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid image id")
		return
	}
	path, contentType, err := s.webUseCase.OpenImageFile(r.Context(), userID, id)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	w.Header().Set("Content-Type", contentType)
	http.ServeFile(w, r, path)
}

func (s *Server) handleMediaVideo(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid video id")
		return
	}
	path, contentType, err := s.webUseCase.OpenVideoFile(r.Context(), userID, id)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	w.Header().Set("Content-Type", contentType)
	http.ServeFile(w, r, path)
}

// toMediaDTO builds a mediaDTO for a generated image/video, resolving URL
// to an authenticated /api/v1/media/{kind}/{id} link (with the current
// request's bearer token echoed as an ?access_token= query param, since
// <img>/<video> tags can't send an Authorization header) once status is no
// longer "generating"/"failed".
func (s *Server) imageDTO(r *http.Request, img domain.GeneratedImage) mediaDTO {
	dto := s.toMediaDTO(r, "images", img.ID, img.ClientID, img.Status)
	dto.PostDraftID, dto.Provider, dto.CostUSD, dto.CreatedAt = img.PostDraftID, img.Provider, img.CostUSD, img.CreatedAt
	dto.Prompt, dto.VariationIndex = img.Prompt, img.VariationIndex
	return dto
}

func (s *Server) videoDTO(r *http.Request, vid domain.GeneratedVideo) mediaDTO {
	dto := s.toMediaDTO(r, "videos", vid.ID, vid.ClientID, vid.Status)
	dto.PostDraftID, dto.ImageID, dto.Provider, dto.CostUSD, dto.CreatedAt = vid.PostDraftID, vid.GeneratedImageID, vid.Provider, vid.CostUSD, vid.CreatedAt
	dto.Prompt, dto.VariationIndex = vid.Prompt, vid.VariationIndex
	return dto
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func (s *Server) toMediaDTO(r *http.Request, kind string, id, clientID int64, status string) mediaDTO {
	dto := mediaDTO{ID: id, ClientID: clientID, Status: status}
	if status != domain.ImageStatusGenerating && status != domain.ImageStatusFailed && status != domain.VideoStatusFailed {
		token, _ := bearerToken(r)
		url := "/api/v1/media/" + kind + "/" + strconv.FormatInt(id, 10)
		// API tokens are never echoed back into URLs; API clients fetch
		// media with their Authorization header instead.
		if m, _ := r.Context().Value(authMethodContextKey).(authMethod); token != "" && m == authMethodJWT {
			url += "?access_token=" + token
		}
		dto.URL = &url
	}
	return dto
}

// --- helpers ------------------------------------------------------------

func pathID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}

func queryID(r *http.Request, name string) (int64, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return 0, errors.New("missing query parameter: " + name)
	}
	return strconv.ParseInt(v, 10, 64)
}

func statusForOwnedResourceErr(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, application.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, domain.ErrInsufficientCredit):
		return http.StatusPaymentRequired
	case errors.Is(err, application.ErrInvalidCredit), errors.Is(err, application.ErrInvalidInput),
		errors.Is(err, domain.ErrWithdrawalBelowMinimum), errors.Is(err, domain.ErrInsufficientReferralBal):
		return http.StatusBadRequest
	case errors.Is(err, application.ErrReferralsUnavailable):
		return http.StatusNotImplemented
	case errors.Is(err, application.ErrSelfDemotion), errors.Is(err, application.ErrLastAdmin):
		// A valid request that conflicts with the current role state, not a
		// server fault and not bad input.
		return http.StatusConflict
	case errors.Is(err, domain.ErrUserNotFound),
		errors.Is(err, domain.ErrClientNotFound),
		errors.Is(err, domain.ErrPostDraftNotFound),
		errors.Is(err, domain.ErrGeneratedImageNotFound),
		errors.Is(err, domain.ErrGeneratedVideoNotFound),
		errors.Is(err, domain.ErrVideoProjectNotFound),
		errors.Is(err, domain.ErrContentSessionNotFound),
		errors.Is(err, domain.ErrAIActionNotFound),
		errors.Is(err, domain.ErrAISessionNotFound):
		return http.StatusNotFound
	default:
		return http.StatusInternalServerError
	}
}

func statusForPublishErr(err error) int {
	switch {
	case errors.Is(err, application.ErrPublishMissingMedia), errors.Is(err, application.ErrPublishNotConfigured):
		return http.StatusUnprocessableEntity
	case errors.Is(err, application.ErrPostAlreadyPublished):
		return http.StatusConflict
	default:
		return statusForOwnedResourceErr(err)
	}
}

// handleListContentSessions returns a page of the client's persisted
// Content Engine sessions, newest first. limit defaults to 20 (max 100);
// an optional kind query parameter restricts the result to one flow.
func (s *Server) handleListContentSessions(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid client id")
		return
	}
	kind := r.URL.Query().Get("kind")
	limit, err := optionalNonNegativeInt(r, "limit")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid limit")
		return
	}
	offset, err := optionalNonNegativeInt(r, "offset")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid offset")
		return
	}
	sessions, total, err := s.webUseCase.ListContentSessions(r.Context(), userID, id, kind, limit, offset)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	out := make([]contentSessionDTO, 0, len(sessions))
	for _, sess := range sessions {
		out = append(out, toContentSessionDTO(sess))
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	writeJSON(w, http.StatusOK, contentSessionListResponse{Sessions: out, Total: total, Limit: limit, Offset: offset})
}

// handleGetContentSession returns a single persisted Content Engine session.
// The list handler is paginated (max 100 per page), so this is the only way to
// open an old session from the Generated content page.
func (s *Server) handleGetContentSession(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid client id")
		return
	}
	sessionID, err := strconv.ParseInt(r.PathValue("sessionID"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	session, err := s.webUseCase.GetContentSession(r.Context(), userID, id, sessionID)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toContentSessionDTO(*session))
}

func optionalNonNegativeInt(r *http.Request, name string) (int, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, errors.New("invalid " + name)
	}
	return n, nil
}
