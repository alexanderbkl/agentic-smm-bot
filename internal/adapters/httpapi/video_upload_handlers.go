package httpapi

import (
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// uploadIdleTimeout aborts an upload request whose body stops arriving. The
// server has no global ReadTimeout (a 1 GB upload on a slow link may
// legitimately take a long time), so without this a request whose body was
// cut short upstream waited for the missing bytes forever.
var uploadIdleTimeout = 60 * time.Second

var errUploadStalled = errors.New("upload stalled")

// idleTimeoutReader pushes the connection read deadline forward on every
// Read, so the deadline only fires when no data arrives for idle.
type idleTimeoutReader struct {
	r       io.Reader
	rc      *http.ResponseController
	idle    time.Duration
	ok      bool
	eof     bool
	stalled bool
}

// withUploadIdleTimeout wraps r.Body with an idle read deadline. The
// returned func must run when the handler is done with the body.
func withUploadIdleTimeout(w http.ResponseWriter, r *http.Request) (restore func()) {
	t := &idleTimeoutReader{r: r.Body, rc: http.NewResponseController(w), idle: uploadIdleTimeout, ok: true}
	r.Body = struct {
		io.Reader
		io.Closer
	}{t, r.Body}
	return t.restore
}

func (t *idleTimeoutReader) Read(p []byte) (int, error) {
	if t.ok {
		if err := t.rc.SetReadDeadline(time.Now().Add(t.idle)); err != nil {
			t.ok = false
		}
	}
	n, err := t.r.Read(p)
	switch {
	case err == io.EOF:
		// The body is complete. Drop the deadline before net/http starts
		// its background connection read, which would otherwise cancel
		// the request context when the deadline fires mid-handler.
		t.eof = true
		if t.ok {
			_ = t.rc.SetReadDeadline(time.Time{})
		}
	case err != nil:
		var ne net.Error
		if errors.Is(err, os.ErrDeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
			t.stalled = true
			err = errUploadStalled
		}
	}
	return n, err
}

// restore leaves a deadline in place whenever body bytes may still be
// pending: after the handler returns, net/http reads and discards up to
// 256 KB of unread body before it writes the response, and with no deadline
// that discard waits forever on a stalled client.
func (t *idleTimeoutReader) restore() {
	switch {
	case !t.ok, t.stalled:
		// After a stall the deadline has already passed, so the discard
		// fails at once and the connection is closed after the reply.
	case t.eof:
		_ = t.rc.SetReadDeadline(time.Time{})
	default:
		_ = t.rc.SetReadDeadline(time.Now().Add(t.idle))
	}
}

type videoUploadDTO struct {
	ID             string                `json:"id"`
	ClientID       *int64                `json:"client_id"`
	Filename       string                `json:"filename"`
	SizeBytes      int64                 `json:"size_bytes"`
	ReceivedBytes  int64                 `json:"received_bytes"`
	ChunkSizeBytes int64                 `json:"chunk_size_bytes"`
	CreatedAt      string                `json:"created_at"`
	UpdatedAt      string                `json:"updated_at"`
	Complete       bool                  `json:"complete"`
	Progress       float64               `json:"progress"`
	ShortsOptions  videoShortsOptionsDTO `json:"shorts_options"`
}

type videoUploadCreateRequest struct {
	Filename  string `json:"filename"`
	SizeBytes int64  `json:"size_bytes"`
	ClientID  *int64 `json:"client_id"`
	// ShortsLength is a length preset (auto, under_30s, 30s_1m, 1m_2m,
	// 2m_3m) and ShortsCount 0 (auto) to 5; both are optional.
	ShortsLength string `json:"shorts_length"`
	ShortsCount  int    `json:"shorts_count"`
}

func toVideoUploadDTO(u *application.VideoUpload) videoUploadDTO {
	progress := 0.0
	if u.SizeBytes > 0 {
		progress = float64(u.ReceivedBytes) / float64(u.SizeBytes)
	}
	return videoUploadDTO{
		ID:             u.ID,
		ClientID:       u.ClientID,
		Filename:       u.Filename,
		SizeBytes:      u.SizeBytes,
		ReceivedBytes:  u.ReceivedBytes,
		ChunkSizeBytes: u.ChunkBytes,
		CreatedAt:      u.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:      u.UpdatedAt.UTC().Format(time.RFC3339),
		Complete:       u.ReceivedBytes == u.SizeBytes,
		Progress:       progress,
		ShortsOptions:  toVideoShortsOptionsDTO(u.ShortsOptions),
	}
}

// writeVideoUploadError maps resumable-upload errors onto HTTP statuses.
func writeVideoUploadError(w http.ResponseWriter, err error) {
	if errors.Is(err, errUploadStalled) {
		writeError(w, http.StatusRequestTimeout, "upload stalled; resume from received_bytes")
		return
	}
	if writeUploadError(w, err) {
		return
	}
	switch {
	case errors.Is(err, application.ErrVideoUploadNotFound):
		writeError(w, http.StatusNotFound, "upload not found")
	case errors.Is(err, application.ErrVideoUploadOffset):
		writeError(w, http.StatusConflict, "offset does not match received_bytes")
	case errors.Is(err, application.ErrVideoUploadBusy):
		writeError(w, http.StatusConflict, "another request is still writing this upload")
	case errors.Is(err, application.ErrVideoUploadIncomplete):
		writeError(w, http.StatusConflict, "upload is not complete")
	case errors.Is(err, application.ErrVideoUploadChunkLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "chunk is larger than chunk_size_bytes or the remaining file size")
	case errors.Is(err, application.ErrVideoQueueFull):
		writeError(w, http.StatusTooManyRequests, "you already have videos processing; wait for one to finish")
	case errors.Is(err, application.ErrForbidden):
		writeError(w, http.StatusForbidden, "client not found")
	case errors.Is(err, application.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		log.Printf("httpapi: video upload: %v", err)
		writeError(w, http.StatusInternalServerError, "could not store upload")
	}
}

// handleCreateVideoUpload starts a resumable upload. The size, client and
// processing slot are all checked here, before any video data is sent.
func (s *Server) handleCreateVideoUpload(w http.ResponseWriter, r *http.Request, userID int64) {
	if !s.requireVideoStudio(w) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var req videoUploadCreateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if strings.TrimSpace(req.Filename) == "" {
		writeError(w, http.StatusBadRequest, "filename is required")
		return
	}
	opts, err := domain.NewVideoShortsOptions(req.ShortsLength, req.ShortsCount)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	upload, err := s.videoStudio.StartUpload(r.Context(), userID, req.ClientID, req.Filename, req.SizeBytes, opts)
	if err != nil {
		writeVideoUploadError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toVideoUploadDTO(upload))
}

func (s *Server) handleGetVideoUpload(w http.ResponseWriter, r *http.Request, userID int64) {
	if !s.requireVideoStudio(w) {
		return
	}
	upload, err := s.videoStudio.GetUpload(r.Context(), userID, r.PathValue("id"))
	if err != nil {
		writeVideoUploadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toVideoUploadDTO(upload))
}

// handleWriteVideoUploadChunk stores the raw request body at ?offset=. A
// chunk may be re-sent at an earlier offset (e.g. after a lost response)
// but may not leave a gap.
func (s *Server) handleWriteVideoUploadChunk(w http.ResponseWriter, r *http.Request, userID int64) {
	if !s.requireVideoStudio(w) {
		return
	}
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		writeError(w, http.StatusBadRequest, "offset query parameter is required")
		return
	}
	if r.ContentLength > application.VideoUploadChunkBytes {
		writeVideoUploadError(w, application.ErrVideoUploadChunkLarge)
		return
	}
	restore := withUploadIdleTimeout(w, r)
	defer restore()
	upload, err := s.videoStudio.WriteUploadChunk(r.Context(), userID, r.PathValue("id"), offset, r.Body)
	if err != nil {
		writeVideoUploadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toVideoUploadDTO(upload))
}

// handleCompleteVideoUpload turns a fully received upload into a queued
// video project. A 429 keeps the upload, so it can be completed later.
func (s *Server) handleCompleteVideoUpload(w http.ResponseWriter, r *http.Request, userID int64) {
	if !s.requireVideoStudio(w) {
		return
	}
	project, err := s.videoStudio.CompleteUpload(r.Context(), userID, r.PathValue("id"))
	if err != nil {
		writeVideoUploadError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, videoProjectCreateResponse{Project: s.videoProjectDTO(*project, false)})
}

func (s *Server) handleDeleteVideoUpload(w http.ResponseWriter, r *http.Request, userID int64) {
	if !s.requireVideoStudio(w) {
		return
	}
	if err := s.videoStudio.CancelUpload(r.Context(), userID, r.PathValue("id")); err != nil {
		writeVideoUploadError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
