package httpapi

import (
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
)

// maxRoastImageBytes caps uploaded draft images; maxRoastBodyBytes leaves
// room for base64 overhead and the other fields.
const (
	maxRoastImageBytes = 10 << 20
	maxRoastBodyBytes  = 15 << 20
)

// --- Newsjack -------------------------------------------------------------

type newsjackRequest struct {
	ClientID   int64  `json:"client_id"`
	TrendInput string `json:"trend_input"`
	Language   string `json:"language"`
	Model      string `json:"model,omitempty"`
	Provider   string `json:"provider,omitempty"`
}

func (s *Server) handleNewsjackIdeas(w http.ResponseWriter, r *http.Request, userID int64) {
	var req newsjackRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.TrendInput) == "" {
		writeError(w, http.StatusBadRequest, "trend_input is required")
		return
	}
	variations, sessionID, err := s.webUseCase.GenerateNewsjackIdeasSession(r.Context(), userID, req.ClientID, req.TrendInput, req.Language, firstNonEmpty(req.Model, req.Provider))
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

// --- Roast My Draft -------------------------------------------------------

type roastRequest struct {
	ClientID    int64  `json:"client_id"`
	DraftText   string `json:"draft_text"`
	ImageBase64 string `json:"image_base64"`
	// ImageMIME is accepted for clients that send it; the image type is
	// detected from its bytes.
	ImageMIME string `json:"image_mime,omitempty"`
	Language  string `json:"language"`
	Model     string `json:"model,omitempty"`
}

type roastResponse struct {
	Critique string   `json:"critique"`
	CostUSD  *float64 `json:"cost_usd,omitempty"`
	// SessionID is the persisted kind="roast" content session (0/omitted
	// when persistence is unavailable).
	SessionID int64 `json:"session_id,omitempty"`
}

// handleRoast accepts either JSON (image as base64, optionally a data URI)
// or multipart/form-data (fields plus an "image" file).
func (s *Server) handleRoast(w http.ResponseWriter, r *http.Request, userID int64) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRoastBodyBytes)
	req, image, err := parseRoastRequest(r)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "request too large")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(image) > maxRoastImageBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "image exceeds 10 MB")
		return
	}
	if strings.TrimSpace(req.DraftText) == "" && len(image) == 0 {
		writeError(w, http.StatusBadRequest, "draft_text or image is required")
		return
	}
	if len(image) > 0 && !strings.HasPrefix(http.DetectContentType(image), "image/") {
		writeError(w, http.StatusBadRequest, "image must be a PNG, JPEG, GIF or WebP file")
		return
	}
	critique, sessionID, err := s.webUseCase.RoastDraft(r.Context(), userID, req.ClientID, req.DraftText, image, req.Language, req.Model)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, roastResponse{Critique: critique.Text, CostUSD: critique.CostUSD, SessionID: sessionID})
}

func parseRoastRequest(r *http.Request) (roastRequest, []byte, error) {
	var req roastRequest
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType == "multipart/form-data" {
		if err := r.ParseMultipartForm(maxRoastBodyBytes); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return req, nil, err
			}
			return req, nil, errors.New("invalid multipart form")
		}
		id, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("client_id")), 10, 64)
		if err != nil {
			return req, nil, errors.New("invalid client_id")
		}
		req.ClientID = id
		req.DraftText = r.FormValue("draft_text")
		req.Language = r.FormValue("language")
		req.Model = r.FormValue("model")
		file, _, err := r.FormFile("image")
		if err != nil {
			if errors.Is(err, http.ErrMissingFile) {
				return req, nil, nil
			}
			return req, nil, errors.New("invalid image upload")
		}
		defer file.Close()
		image, err := io.ReadAll(io.LimitReader(file, maxRoastImageBytes+1))
		if err != nil {
			return req, nil, errors.New("failed to read image")
		}
		return req, image, nil
	}

	if err := decodeJSON(r, &req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return req, nil, err
		}
		return req, nil, errors.New("invalid request body")
	}
	encoded := strings.TrimSpace(req.ImageBase64)
	if encoded == "" {
		return req, nil, nil
	}
	if strings.HasPrefix(encoded, "data:") {
		if i := strings.Index(encoded, ","); i >= 0 {
			encoded = encoded[i+1:]
		}
	}
	image, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		if image, err = base64.RawStdEncoding.DecodeString(encoded); err != nil {
			return req, nil, errors.New("image_base64 is not valid base64")
		}
	}
	return req, image, nil
}

// --- One-Click Month ------------------------------------------------------

type bulkPlanRequest struct {
	ClientID int64  `json:"client_id"`
	Theme    string `json:"theme"`
	Language string `json:"language"`
	Count    int    `json:"count"`
	Model    string `json:"model,omitempty"`
	// MediaType is "text", "image" or "video" (default "image").
	MediaType string `json:"media_type,omitempty"`
	// WithImages is the deprecated predecessor of MediaType; it is only
	// read when MediaType is empty (false = "text").
	WithImages *bool `json:"with_images,omitempty"`
}

type bulkPlanItemDTO struct {
	PostDraftID int64      `json:"post_draft_id"`
	Caption     string     `json:"caption"`
	ScheduledAt *time.Time `json:"scheduled_at,omitempty"`
	ImageID     *int64     `json:"image_id,omitempty"`
	VideoID     *int64     `json:"video_id,omitempty"`
	Error       string     `json:"error,omitempty"`
}

type bulkPlanJobDTO struct {
	JobID     string            `json:"job_id"`
	ClientID  int64             `json:"client_id"`
	Status    string            `json:"status"`
	Total     int               `json:"total"`
	Completed int               `json:"completed"`
	Failed    int               `json:"failed"`
	Error     string            `json:"error,omitempty"`
	Items     []bulkPlanItemDTO `json:"items"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

func toBulkPlanJobDTO(job *application.BulkPlanJob) bulkPlanJobDTO {
	dto := bulkPlanJobDTO{
		JobID: job.ID, ClientID: job.ClientID, Status: job.Status, Total: job.Total,
		Completed: job.Completed, Failed: job.Failed, Error: job.Error,
		Items: make([]bulkPlanItemDTO, 0, len(job.Items)), CreatedAt: job.CreatedAt, UpdatedAt: job.UpdatedAt,
	}
	for _, it := range job.Items {
		if it.PostDraftID == 0 && it.Error == "" {
			// Not processed yet.
			continue
		}
		dto.Items = append(dto.Items, bulkPlanItemDTO{
			PostDraftID: it.PostDraftID, Caption: it.Caption, ScheduledAt: it.ScheduledAt, ImageID: it.ImageID, VideoID: it.VideoID, Error: it.Error,
		})
	}
	return dto
}

func (s *Server) handleStartBulkPlan(w http.ResponseWriter, r *http.Request, userID int64) {
	var req bulkPlanRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	mediaType := req.MediaType
	if mediaType == "" && req.WithImages != nil && !*req.WithImages {
		mediaType = application.BulkMediaText
	}
	chatID := int64(0)
	if claims := claimsFromContext(r.Context()); claims != nil {
		chatID = claims.TelegramID
	}
	job, err := s.webUseCase.StartBulkPlan(r.Context(), userID, application.BulkPlanInput{
		ClientID: req.ClientID, Theme: req.Theme, Language: req.Language, Count: req.Count,
		Model: req.Model, MediaType: mediaType, ChatID: chatID,
	})
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	w.Header().Set("Location", "/api/v1/posts/bulk-plan/"+job.ID)
	writeJSON(w, http.StatusAccepted, toBulkPlanJobDTO(job))
}

func (s *Server) handleGetBulkPlan(w http.ResponseWriter, r *http.Request, userID int64) {
	job, err := s.webUseCase.GetBulkPlan(r.Context(), userID, r.PathValue("job_id"))
	if err != nil {
		if errors.Is(err, application.ErrBulkPlanNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toBulkPlanJobDTO(job))
}

// --- Settings -------------------------------------------------------------

type timezoneOptionDTO struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type languageOptionDTO struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type settingsOptionsResponse struct {
	Timezones []timezoneOptionDTO `json:"timezones"`
	Languages []languageOptionDTO `json:"languages"`
}

func (s *Server) handleSettingsOptions(w http.ResponseWriter, r *http.Request, _ int64) {
	timezones, languages := s.webUseCase.SettingsOptions()
	resp := settingsOptionsResponse{
		Timezones: make([]timezoneOptionDTO, 0, len(timezones)),
		Languages: make([]languageOptionDTO, 0, len(languages)),
	}
	for _, tz := range timezones {
		resp.Timezones = append(resp.Timezones, timezoneOptionDTO{ID: tz.Value, Label: tz.Label})
	}
	for _, l := range languages {
		resp.Languages = append(resp.Languages, languageOptionDTO{Code: l.Value, Name: l.Label})
	}
	writeJSON(w, http.StatusOK, resp)
}

type updateSettingsRequest struct {
	Timezone          *string `json:"timezone,omitempty"`
	PreferredLanguage *string `json:"preferred_language,omitempty"`
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request, userID int64) {
	var req updateSettingsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Timezone == nil && req.PreferredLanguage == nil {
		writeError(w, http.StatusBadRequest, "nothing to update")
		return
	}
	p, err := s.webUseCase.UpdateSettings(r.Context(), userID, req.Timezone, req.PreferredLanguage)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toMeResponse(p))
}
