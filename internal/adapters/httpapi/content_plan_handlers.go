package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
)

// --- Content Plan --------------------------------------------------------

type contentPlanRequest struct {
	ClientID    int64  `json:"client_id"`
	Days        int    `json:"days"`
	PostsPerDay int    `json:"posts_per_day"`
	Kind        string `json:"kind,omitempty"`
	Theme       string `json:"theme,omitempty"`
	MasterPlan  string `json:"master_plan,omitempty"`
	Language    string `json:"language,omitempty"`
	Model       string `json:"model,omitempty"`
	Provider    string `json:"provider,omitempty"`
}

type contentPlanSlotDTO struct {
	Index       int       `json:"index"`
	ScheduledAt time.Time `json:"scheduled_at"`
	Kind        string    `json:"kind"`
	Generated   bool      `json:"generated"`
	Keep        bool      `json:"keep"`
	Caption     string    `json:"caption"`
	CaptionIG   string    `json:"caption_instagram,omitempty"`
	CaptionTT   string    `json:"caption_tiktok,omitempty"`
	CaptionLI   string    `json:"caption_linkedin,omitempty"`
	Hashtags    []string  `json:"hashtags"`
	ImagePrompt string    `json:"image_prompt,omitempty"`
	CostUSD     *float64  `json:"cost_usd,omitempty"`
	PostDraftID int64     `json:"post_draft_id,omitempty"`
	ImageID     *int64    `json:"image_id,omitempty"`
	VideoID     *int64    `json:"video_id,omitempty"`
	Error       string    `json:"error,omitempty"`
	MediaReady  bool      `json:"media_ready"`
	// UploadedMedia is true when the slot uses a user-uploaded image/video
	// (attached as-is on save, without calling a generation provider).
	UploadedMedia bool `json:"uploaded_media"`
	UploadedImage bool `json:"uploaded_image"`
	UploadedVideo bool `json:"uploaded_video"`
}

type contentPlanDTO struct {
	ID          string               `json:"id"`
	ClientID    int64                `json:"client_id"`
	ClientName  string               `json:"client_name,omitempty"`
	Days        int                  `json:"days"`
	PostsPerDay int                  `json:"posts_per_day"`
	Kind        string               `json:"kind"`
	Theme       string               `json:"theme,omitempty"`
	MasterPlan  string               `json:"master_plan,omitempty"`
	Language    string               `json:"language"`
	Model       string               `json:"model,omitempty"`
	Status      string               `json:"status"`
	Busy        bool                 `json:"busy"`
	Slots       []contentPlanSlotDTO `json:"slots"`
	Saved       int                  `json:"saved"`
	Failed      int                  `json:"failed"`
	CreatedAt   time.Time            `json:"created_at"`
	UpdatedAt   time.Time            `json:"updated_at"`
}

type contentPlanListResponse struct {
	Plans []contentPlanDTO `json:"plans"`
}

type contentPlanGenerateRequest struct {
	SlotIndexes []int `json:"slot_indexes,omitempty"`
}

type contentPlanSlotPatchRequest struct {
	Caption *string `json:"caption,omitempty"`
	Kind    *string `json:"kind,omitempty"`
	Keep    *bool   `json:"keep,omitempty"`
}

type contentPlanSaveRequest struct {
	// WithMedia defaults to true: generate media for slots that don't have
	// an uploaded image/video.
	WithMedia *bool `json:"with_media,omitempty"`
}

type contentPlanSaveResponse struct {
	Plan   contentPlanDTO `json:"plan"`
	Saved  int            `json:"saved"`
	Failed int            `json:"failed"`
}

func toContentPlanDTO(p *application.ContentPlan) contentPlanDTO {
	dto := contentPlanDTO{
		ID: p.ID, ClientID: p.ClientID, ClientName: p.ClientName, Days: p.Days,
		PostsPerDay: p.PerDay, Kind: p.Kind, Theme: p.Theme, MasterPlan: p.MasterPlan,
		Language: p.Language, Model: p.Model, Status: p.Status, Busy: p.Busy,
		Slots: make([]contentPlanSlotDTO, 0, len(p.Slots)), CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
	for _, s := range p.Slots {
		hashtags := s.Variation.Hashtags
		if hashtags == nil {
			hashtags = []string{}
		}
		dto.Slots = append(dto.Slots, contentPlanSlotDTO{
			Index: s.Index, ScheduledAt: s.At, Kind: s.Kind, Generated: s.Generated, Keep: s.Keep,
			Caption: s.Variation.Caption, CaptionIG: s.Variation.CaptionInstagram,
			CaptionTT: s.Variation.CaptionTikTok, CaptionLI: s.Variation.CaptionLinkedIn,
			Hashtags: hashtags, ImagePrompt: s.Variation.ImagePrompt, CostUSD: s.Variation.CostUSD,
			PostDraftID: s.PostDraftID, ImageID: s.ImageID, VideoID: s.VideoID, Error: s.Error,
			UploadedMedia: s.HasUploadedMedia(),
			UploadedImage: s.HasUploadedImage(),
			UploadedVideo: s.HasUploadedVideo(),
			MediaReady:    s.HasUploadedMedia() || s.ImageID != nil || s.VideoID != nil || s.Variation.ImagePrompt != "",
		})
		if s.PostDraftID != 0 {
			dto.Saved++
		}
		if s.Error != "" && s.PostDraftID == 0 {
			dto.Failed++
		}
	}
	return dto
}

func (s *Server) handleCreateContentPlan(w http.ResponseWriter, r *http.Request, userID int64) {
	var req contentPlanRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	plan, err := s.webUseCase.CreateContentPlan(r.Context(), userID, application.ContentPlanInput{
		ClientID: req.ClientID, Days: req.Days, PostsPerDay: req.PostsPerDay, Kind: req.Kind,
		Theme: req.Theme, MasterPlan: req.MasterPlan, Language: req.Language,
		Model: firstNonEmpty(req.Model, req.Provider),
	})
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	w.Header().Set("Location", "/api/v1/content-plans/"+plan.ID)
	writeJSON(w, http.StatusCreated, toContentPlanDTO(plan))
}

func (s *Server) handleListContentPlans(w http.ResponseWriter, r *http.Request, userID int64) {
	plans := s.webUseCase.ListContentPlans(userID)
	out := make([]contentPlanDTO, 0, len(plans))
	for _, p := range plans {
		out = append(out, toContentPlanDTO(p))
	}
	writeJSON(w, http.StatusOK, contentPlanListResponse{Plans: out})
}

func (s *Server) handleGetContentPlan(w http.ResponseWriter, r *http.Request, userID int64) {
	plan, err := s.webUseCase.GetContentPlan(userID, r.PathValue("id"))
	if err != nil {
		writeContentPlanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toContentPlanDTO(plan))
}

func (s *Server) handleDeleteContentPlan(w http.ResponseWriter, r *http.Request, userID int64) {
	if err := s.webUseCase.DeleteContentPlan(userID, r.PathValue("id")); err != nil {
		writeContentPlanError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleUpdateContentPlanSlot(w http.ResponseWriter, r *http.Request, userID int64) {
	index, err := pathIndex(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid slot index")
		return
	}
	var req contentPlanSlotPatchRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	plan, err := s.webUseCase.UpdateContentPlanSlot(userID, r.PathValue("id"), index, application.ContentPlanSlotPatch{
		Caption: req.Caption, Kind: req.Kind, Keep: req.Keep,
	})
	if err != nil {
		writeContentPlanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toContentPlanDTO(plan))
}

func (s *Server) handleGenerateContentPlan(w http.ResponseWriter, r *http.Request, userID int64) {
	var req contentPlanGenerateRequest
	// An empty body means "all ungenerated slots".
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	plan, err := s.webUseCase.GenerateContentPlanSlots(r.Context(), userID, r.PathValue("id"), req.SlotIndexes)
	if err != nil {
		writeContentPlanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toContentPlanDTO(plan))
}

func (s *Server) handleUploadContentPlanSlotMedia(w http.ResponseWriter, r *http.Request, userID int64) {
	index, err := pathIndex(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid slot index")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBodyBytes)
	data, err := parseUploadMediaRequest(r)
	if err != nil {
		writeParseError(w, err, "file must be at most 50 MB")
		return
	}
	plan, err := s.webUseCase.SetContentPlanSlotMedia(r.Context(), userID, r.PathValue("id"), index, data)
	if err != nil {
		writeContentPlanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toContentPlanDTO(plan))
}

func (s *Server) handleSaveContentPlan(w http.ResponseWriter, r *http.Request, userID int64) {
	var req contentPlanSaveRequest
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	withMedia := req.WithMedia == nil || *req.WithMedia
	chatID := int64(0)
	if claims := claimsFromContext(r.Context()); claims != nil {
		chatID = claims.TelegramID
	}
	result, err := s.webUseCase.SaveContentPlan(r.Context(), userID, r.PathValue("id"), withMedia, chatID)
	if err != nil {
		writeContentPlanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, contentPlanSaveResponse{
		Plan: toContentPlanDTO(result.Plan), Saved: result.Saved, Failed: result.Failed,
	})
}

func pathIndex(r *http.Request) (int, error) {
	return strconv.Atoi(r.PathValue("index"))
}

func writeContentPlanError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, application.ErrContentPlanNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, application.ErrPublishNotConfigured):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		writeError(w, statusForOwnedResourceErr(err), err.Error())
	}
}
