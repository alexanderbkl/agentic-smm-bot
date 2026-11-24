package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// --- DTOs -----------------------------------------------------------------

type videoProjectSegmentDTO struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

type videoProjectCaptionDTO struct {
	Language string `json:"language"`
	Label    string `json:"label"`
	SRTURL   string `json:"srt_url"`
	VTTURL   string `json:"vtt_url"`
	IsSource bool   `json:"is_source"`
}

type videoProjectShortRenderDTO struct {
	Language string `json:"language"`
	Label    string `json:"label"`
	URL      string `json:"url"`
}

type videoProjectShortDTO struct {
	Index        int     `json:"index"`
	Start        float64 `json:"start"`
	End          float64 `json:"end"`
	Duration     float64 `json:"duration"`
	Title        string  `json:"title"`
	Hook         string  `json:"hook"`
	Reason       string  `json:"reason"`
	Score        float64 `json:"score"`
	OverlayTitle string  `json:"overlay_title,omitempty"`
	// OverlayTitles holds the per-language title burned into each
	// caption-language render.
	OverlayTitles map[string]string            `json:"overlay_titles,omitempty"`
	VideoURL      string                       `json:"video_url,omitempty"`
	PosterURL     string                       `json:"poster_url,omitempty"`
	Renders       []videoProjectShortRenderDTO `json:"renders"`
}

// videoShortsOptionsDTO is the shorts length preset and count picked at
// upload time; count 0 means automatic.
type videoShortsOptionsDTO struct {
	Length string `json:"length"`
	Count  int    `json:"count"`
}

func toVideoShortsOptionsDTO(opts domain.VideoShortsOptions) videoShortsOptionsDTO {
	opts = opts.Normalized()
	return videoShortsOptionsDTO{Length: opts.Length, Count: opts.Count}
}

// parseShortsOptionsQuery reads ?shorts_length= and ?shorts_count= (both
// optional; empty means automatic).
func parseShortsOptionsQuery(r *http.Request) (domain.VideoShortsOptions, error) {
	query := r.URL.Query()
	count := 0
	if raw := strings.TrimSpace(query.Get("shorts_count")); raw != "" && raw != "auto" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return domain.VideoShortsOptions{}, fmt.Errorf("%w: shorts_count must be a number", domain.ErrInvalidShortsOptions)
		}
		count = parsed
	}
	return domain.NewVideoShortsOptions(query.Get("shorts_length"), count)
}

type videoProjectAssetsDTO struct {
	PosterURL       string  `json:"poster_url,omitempty"`
	ContactSheetURL string  `json:"contact_sheet_url,omitempty"`
	PreviewURL      string  `json:"preview_url,omitempty"`
	PreviewSeconds  float64 `json:"preview_seconds,omitempty"`
	SubtitledURL    string  `json:"subtitled_url,omitempty"`
	SourceURL       string  `json:"source_url,omitempty"`
}

type videoProjectAnalysisDTO struct {
	Title    string   `json:"title"`
	Summary  string   `json:"summary"`
	Hook     string   `json:"hook"`
	Tags     []string `json:"tags"`
	Topics   []string `json:"topics"`
	Language string   `json:"language"`
}

type videoProjectDTO struct {
	ID                int64                    `json:"id"`
	ClientID          *int64                   `json:"client_id,omitempty"`
	Title             string                   `json:"title"`
	Status            string                   `json:"status"`
	Progress          int                      `json:"progress"`
	Stage             string                   `json:"stage,omitempty"`
	SourceFilename    string                   `json:"source_filename"`
	SourceSizeBytes   int64                    `json:"source_size_bytes"`
	DurationSeconds   float64                  `json:"duration_seconds"`
	Width             int                      `json:"width"`
	Height            int                      `json:"height"`
	Language          string                   `json:"language"`
	ErrorMessage      string                   `json:"error_message,omitempty"`
	CreatedAt         time.Time                `json:"created_at"`
	UpdatedAt         time.Time                `json:"updated_at"`
	Transcript        string                   `json:"transcript,omitempty"`
	Segments          []videoProjectSegmentDTO `json:"segments,omitempty"`
	Captions          []videoProjectCaptionDTO `json:"captions"`
	Analysis          videoProjectAnalysisDTO  `json:"analysis"`
	ShortsOptions     videoShortsOptionsDTO    `json:"shorts_options"`
	Shorts            []videoProjectShortDTO   `json:"shorts"`
	Assets            videoProjectAssetsDTO    `json:"assets"`
	TranslationErrors map[string]string        `json:"translation_errors,omitempty"`

	// ChargedUSD is what processing this video cost, billed when the upload
	// was accepted. Refunded is true when a permanently failed run credited
	// the charge back.
	ChargedUSD float64 `json:"charged_usd"`
	Refunded   bool    `json:"refunded"`
}

type videoProjectListResponse struct {
	Projects []videoProjectDTO `json:"projects"`
	Total    int64             `json:"total"`
	// PricePerMinuteUSD is the studio's current rate, so the client can show
	// an estimate before an upload instead of hardcoding the price.
	PricePerMinuteUSD float64 `json:"price_per_minute_usd"`
}

type videoProjectCreateResponse struct {
	Project videoProjectDTO `json:"project"`
}

type videoProjectUpdateRequest struct {
	Title string `json:"title"`
}

type videoShortRenderRequest struct {
	Language string `json:"language"`
}

// --- Handlers -------------------------------------------------------------

func (s *Server) requireVideoStudio(w http.ResponseWriter) bool {
	if s.videoStudio == nil {
		writeError(w, http.StatusNotImplemented, "video studio is not configured")
		return false
	}
	return true
}

// handleCreateVideoProject accepts a multipart upload and streams the file
// part straight into storage.
//
// It deliberately avoids r.ParseMultipartForm: that writes the whole body to
// os.TempDir() first, which on this host is tmpfs, i.e. RAM. A 300 MB upload
// therefore cost 300 MB of memory before a single byte reached the video
// directory, and the web API was OOM-killed mid-upload. Streaming means the
// upload costs a 32 KB copy buffer regardless of file size.
//
// client_id is read from the query string so ownership can be checked before
// any data is stored; the legacy multipart field still works when it arrives
// before the file part.
//
// Uploads larger than a few MB should use the resumable /video-uploads flow
// instead: proxies in front of the API (including the Next.js rewrite, which
// forwards at most 10 MB of a body) may cut a single large request short.
func (s *Server) handleCreateVideoProject(w http.ResponseWriter, r *http.Request, userID int64) {
	if !s.requireVideoStudio(w) {
		return
	}
	limit := s.videoStudio.MaxUploadBytes
	if limit <= 0 {
		limit = 1 << 30
	}

	clientID, err := parseClientIDParam(r.URL.Query().Get("client_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid client_id")
		return
	}
	shortsOptions, err := parseShortsOptionsQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Multipart boundaries and headers are small; the slack only has to cover
	// them, not the file.
	if r.ContentLength > limit+1<<20 {
		writeError(w, http.StatusRequestEntityTooLarge, "video file is too large")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit+1<<20)
	restore := withUploadIdleTimeout(w, r)
	defer restore()
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart upload")
		return
	}

	var project *domain.VideoProject
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if errors.Is(err, errUploadStalled) {
				writeError(w, http.StatusRequestTimeout, "upload stalled")
				return
			}
			if writeUploadError(w, err) {
				return
			}
			writeError(w, http.StatusBadRequest, "invalid multipart upload")
			return
		}

		switch part.FormName() {
		case "file":
			if project != nil {
				_ = part.Close()
				writeError(w, http.StatusBadRequest, "only one file may be uploaded")
				return
			}
			project, err = s.videoStudio.CreateProject(r.Context(), userID, clientID, part.FileName(), shortsOptions, part)
			_ = part.Close()
			if err != nil {
				if errors.Is(err, errUploadStalled) {
					writeError(w, http.StatusRequestTimeout, "upload stalled")
					return
				}
				if writeUploadError(w, err) {
					return
				}
				if errors.Is(err, application.ErrVideoTooLarge) {
					writeError(w, http.StatusRequestEntityTooLarge, "video file is too large")
					return
				}
				if errors.Is(err, application.ErrVideoQueueFull) {
					writeError(w, http.StatusTooManyRequests, "you already have videos processing; wait for one to finish")
					return
				}
				if errors.Is(err, application.ErrForbidden) {
					writeError(w, http.StatusForbidden, "client not found")
					return
				}
				writeError(w, statusForOwnedResourceErr(err), err.Error())
				return
			}
		case "client_id":
			// Only meaningful before the file part; the frontend now sends
			// the value as a query parameter instead.
			if clientID == nil {
				raw, err := io.ReadAll(io.LimitReader(part, 32))
				if err == nil {
					clientID, _ = parseClientIDParam(string(raw))
				}
			}
			_ = part.Close()
		default:
			_ = part.Close()
		}
	}

	if project == nil {
		writeError(w, http.StatusBadRequest, "missing file field")
		return
	}
	writeJSON(w, http.StatusAccepted, videoProjectCreateResponse{Project: s.videoProjectDTO(*project, false)})
}

// writeUploadError maps an upload read failure onto an HTTP response and
// reports whether it handled it.
func writeUploadError(w http.ResponseWriter, err error) bool {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) || strings.Contains(err.Error(), "request body too large") {
		writeError(w, http.StatusRequestEntityTooLarge, "video file is too large")
		return true
	}
	if errors.Is(err, application.ErrVideoTooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "video file is too large")
		return true
	}
	if errors.Is(err, context.Canceled) {
		// The browser gave up; nothing to report to it.
		return true
	}
	return false
}

func parseClientIDParam(raw string) (*int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

func (s *Server) handleListVideoProjects(w http.ResponseWriter, r *http.Request, userID int64) {
	if !s.requireVideoStudio(w) {
		return
	}
	var clientID *int64
	if raw := r.URL.Query().Get("client_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid client_id")
			return
		}
		clientID = &id
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	projects, total, err := s.videoStudio.ListProjects(r.Context(), userID, clientID, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]videoProjectDTO, 0, len(projects))
	for _, project := range projects {
		out = append(out, s.videoProjectDTO(project, false))
	}
	writeJSON(w, http.StatusOK, videoProjectListResponse{
		Projects:          out,
		Total:             total,
		PricePerMinuteUSD: s.videoStudio.PricePerMinuteUSD(),
	})
}

func (s *Server) handleGetVideoProject(w http.ResponseWriter, r *http.Request, userID int64) {
	if !s.requireVideoStudio(w) {
		return
	}
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid video project id")
		return
	}
	project, err := s.videoStudio.GetProject(r.Context(), userID, id)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.videoProjectDTO(*project, true))
}

func (s *Server) handleUpdateVideoProject(w http.ResponseWriter, r *http.Request, userID int64) {
	if !s.requireVideoStudio(w) {
		return
	}
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid video project id")
		return
	}
	var req videoProjectUpdateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	project, err := s.videoStudio.RenameProject(r.Context(), userID, id, req.Title)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.videoProjectDTO(*project, true))
}

func (s *Server) handleDeleteVideoProject(w http.ResponseWriter, r *http.Request, userID int64) {
	if !s.requireVideoStudio(w) {
		return
	}
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid video project id")
		return
	}
	if err := s.videoStudio.DeleteProject(r.Context(), userID, id); err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRenderVideoShort(w http.ResponseWriter, r *http.Request, userID int64) {
	if !s.requireVideoStudio(w) {
		return
	}
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid video project id")
		return
	}
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil || index < 0 {
		writeError(w, http.StatusBadRequest, "invalid short index")
		return
	}
	var req videoShortRenderRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if _, err := s.videoStudio.RenderShortLanguage(r.Context(), userID, id, index, strings.ToLower(strings.TrimSpace(req.Language))); err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	project, err := s.videoStudio.GetProject(r.Context(), userID, id)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.videoProjectDTO(*project, true))
}

func (s *Server) handleVideoProjectMedia(w http.ResponseWriter, r *http.Request, userID int64) {
	if !s.requireVideoStudio(w) {
		return
	}
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid video project id")
		return
	}
	index := 0
	if raw := r.URL.Query().Get("index"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			index = parsed
		}
	}
	asset, err := s.videoStudio.Asset(r.Context(), userID, id, r.PathValue("kind"), r.URL.Query().Get("lang"), index)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), "video asset not found")
		return
	}

	f, err := os.Open(asset.Path)
	if err != nil {
		writeError(w, http.StatusNotFound, "video asset not found")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read video asset")
		return
	}

	contentType := mediaContentType(asset.Path)
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	if r.URL.Query().Get("download") != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", asset.Filename))
	}
	w.Header().Set("Accept-Ranges", "bytes")
	http.ServeContent(w, r, asset.Filename, info.ModTime(), f)
}

func mediaContentType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".srt":
		return "application/x-subrip; charset=utf-8"
	case ".vtt":
		return "text/vtt; charset=utf-8"
	default:
		return mime.TypeByExtension(filepath.Ext(path))
	}
}

func (s *Server) videoProjectDTO(project domain.VideoProject, detail bool) videoProjectDTO {
	dto := videoProjectDTO{
		ID:              project.ID,
		ClientID:        project.ClientID,
		Title:           project.Title,
		Status:          project.Status,
		Progress:        videoProjectProgress(project),
		Stage:           videoProjectStage(project),
		SourceFilename:  project.SourceFilename,
		SourceSizeBytes: project.SourceSizeBytes,
		DurationSeconds: project.DurationSeconds,
		Width:           project.Width,
		Height:          project.Height,
		Language:        project.Language,
		ErrorMessage:    project.ErrorMessage,
		ChargedUSD:      project.ChargedUSD,
		Refunded:        project.RefundedAt != nil,
		CreatedAt:       project.CreatedAt,
		UpdatedAt:       project.UpdatedAt,
		Captions:        []videoProjectCaptionDTO{},
		ShortsOptions:   toVideoShortsOptionsDTO(project.ShortsOptions),
		Shorts:          []videoProjectShortDTO{},
		Analysis: videoProjectAnalysisDTO{
			Title:    project.Analysis.Title,
			Summary:  project.Analysis.Summary,
			Hook:     project.Analysis.Hook,
			Tags:     nonNilStrings(project.Analysis.Tags),
			Topics:   nonNilStrings(project.Analysis.Topics),
			Language: project.Analysis.Language,
		},
		Assets: videoProjectAssetsDTO{
			SourceURL:      fmt.Sprintf("/api/v1/media/video-projects/%d/source", project.ID),
			SubtitledURL:   mediaURL(project.ID, "subtitled", "", 0),
			PreviewSeconds: project.Assets.PreviewSeconds,
		},
	}
	if project.Assets.Poster != "" {
		dto.Assets.PosterURL = mediaURL(project.ID, "poster", "", 0)
	}
	if project.Assets.ContactSheet != "" {
		dto.Assets.ContactSheetURL = mediaURL(project.ID, "contact", "", 0)
	}
	if project.Assets.Preview != "" {
		dto.Assets.PreviewURL = mediaURL(project.ID, "preview", "", 0)
	}
	if project.Assets.Subtitled == "" {
		dto.Assets.SubtitledURL = ""
	}

	for _, lang := range domain.CaptionLanguages {
		caption, ok := project.Captions[lang]
		if !ok || caption.SRT == "" {
			continue
		}
		dto.Captions = append(dto.Captions, videoProjectCaptionDTO{
			Language: lang,
			Label:    domain.CaptionLanguageLabel(lang),
			SRTURL:   mediaURL(project.ID, "caption-srt", lang, 0),
			VTTURL:   mediaURL(project.ID, "caption-vtt", lang, 0),
			IsSource: lang == project.Language,
		})
	}

	for _, short := range project.Shorts {
		item := videoProjectShortDTO{
			Index:    short.Index,
			Start:    short.Start,
			End:      short.End,
			Duration: short.End - short.Start,
			Title:    short.Title,
			Hook:     short.Hook,
			Reason:   short.Reason,
			Score:    short.Score,
			Renders:  []videoProjectShortRenderDTO{},
		}
		item.OverlayTitle = short.OverlayTitle
		if len(short.OverlayTitles) > 0 {
			item.OverlayTitles = short.OverlayTitles
		}
		if short.FilePath != "" {
			item.VideoURL = mediaURL(project.ID, "short", "", short.Index)
		}
		if short.ThumbnailPath != "" {
			item.PosterURL = mediaURL(project.ID, "short-poster", "", short.Index)
		}
		for _, lang := range domain.CaptionLanguages {
			if short.Renders[lang] != "" {
				item.Renders = append(item.Renders, videoProjectShortRenderDTO{
					Language: lang,
					Label:    domain.CaptionLanguageLabel(lang),
					URL:      mediaURL(project.ID, "short-render", lang, short.Index),
				})
			}
		}
		dto.Shorts = append(dto.Shorts, item)
	}

	if detail {
		var b strings.Builder
		for _, seg := range project.Transcript.Segments {
			if b.Len() > 0 {
				b.WriteString(" ")
			}
			b.WriteString(seg.Text)
		}
		dto.Transcript = strings.TrimSpace(b.String())
		dto.Segments = make([]videoProjectSegmentDTO, 0, len(project.Transcript.Segments))
		for _, seg := range project.Transcript.Segments {
			dto.Segments = append(dto.Segments, videoProjectSegmentDTO{Start: seg.Start, End: seg.End, Text: seg.Text})
		}
		if raw, ok := project.Metadata["translation_errors"]; ok {
			if encoded, err := json.Marshal(raw); err == nil {
				_ = json.Unmarshal(encoded, &dto.TranslationErrors)
			}
		}
	}
	return dto
}

func mediaURL(projectID int64, kind, lang string, index int) string {
	url := fmt.Sprintf("/api/v1/media/video-projects/%d/%s", projectID, kind)
	query := []string{}
	if lang != "" {
		query = append(query, "lang="+lang)
	}
	if kind == "short" || kind == "short-poster" || kind == "short-render" {
		query = append(query, "index="+strconv.Itoa(index))
	}
	if len(query) > 0 {
		url += "?" + strings.Join(query, "&")
	}
	return url
}

func videoProjectProgress(project domain.VideoProject) int {
	switch project.Status {
	case domain.VideoProjectStatusUploaded:
		return 5
	case domain.VideoProjectStatusQueued:
		return 10
	case domain.VideoProjectStatusProcessing:
		// The pipeline writes its own stage progress, which is the only
		// honest number for a long transcription. Fall back to coarse
		// milestones for rows written before that existed.
		if value, ok := metadataInt(project.Metadata, "progress"); ok {
			return clampPercent(value)
		}
		if len(project.Transcript.Segments) > 0 {
			if len(project.Shorts) > 0 {
				return 85
			}
			return 55
		}
		return 25
	case domain.VideoProjectStatusReady:
		return 100
	case domain.VideoProjectStatusFailed:
		return 100
	default:
		return 0
	}
}

func videoProjectStage(project domain.VideoProject) string {
	switch project.Status {
	case domain.VideoProjectStatusUploaded, domain.VideoProjectStatusQueued:
		return "Waiting in the queue"
	case domain.VideoProjectStatusProcessing:
		if stage, ok := project.Metadata["stage"].(string); ok {
			return stage
		}
		return "Processing"
	case domain.VideoProjectStatusFailed:
		return "Failed"
	default:
		return ""
	}
}

func metadataInt(metadata map[string]any, key string) (int, bool) {
	if metadata == nil {
		return 0, false
	}
	switch value := metadata[key].(type) {
	case float64:
		return int(value), true
	case int:
		return value, true
	case int64:
		return int(value), true
	case json.Number:
		parsed, err := value.Int64()
		if err != nil {
			return 0, false
		}
		return int(parsed), true
	case string:
		// Older rows stored progress as a JSON string because the
		// jsonb_build_object parameter was untyped; keep reading them.
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func clampPercent(value int) int {
	if value < 0 {
		return 0
	}
	if value > 100 {
		return 100
	}
	return value
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
