package httpapi

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

const (
	maxEditImageBytes = 10 << 20
	// base64 adds ~33%, plus room for the other fields.
	maxEditBodyBytes   = ports.MaxEditImages*maxEditImageBytes*4/3 + 1<<20
	maxUploadFileBytes = 50 << 20
	maxUploadBodyBytes = maxUploadFileBytes*4/3 + 1<<20
)

// errTooLarge is returned by the request parsers below when an individual
// file exceeds its limit (as opposed to the whole body).
var errTooLarge = errors.New("file too large")

func isMultipart(r *http.Request) bool {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return mediaType == "multipart/form-data"
}

func readFormFile(fh *multipart.FileHeader, limit int64) ([]byte, error) {
	f, err := fh.Open()
	if err != nil {
		return nil, errors.New("invalid file upload")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, errors.New("failed to read file")
	}
	if int64(len(data)) > limit {
		return nil, errTooLarge
	}
	return data, nil
}

func decodeBase64File(s string, limit int) ([]byte, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "data:") {
		if i := strings.IndexByte(s, ','); i >= 0 {
			s = s[i+1:]
		}
	}
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, errors.New("invalid base64 file data")
	}
	if len(data) > limit {
		return nil, errTooLarge
	}
	return data, nil
}

func writeParseError(w http.ResponseWriter, err error, tooLargeMsg string) {
	var maxBytes *http.MaxBytesError
	switch {
	case errors.As(err, &maxBytes):
		writeError(w, http.StatusRequestEntityTooLarge, "request too large")
	case errors.Is(err, errTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, tooLargeMsg)
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// --- Image edit / generate from photos -----------------------------------

type editImageRequest struct {
	ClientID     int64    `json:"client_id"`
	Prompt       string   `json:"prompt"`
	ImagesBase64 []string `json:"images_base64"`
	Language     string   `json:"language"`
	Model        string   `json:"model,omitempty"`
}

// handleEditImage is the REST counterpart of the bot's "🖼 Generate from
// photos" / "✏️ Edit a photo" wizards. Accepts JSON (images as base64 or
// data URIs) or multipart/form-data (repeated "image" file fields).
func (s *Server) handleEditImage(w http.ResponseWriter, r *http.Request, userID int64) {
	r.Body = http.MaxBytesReader(w, r.Body, maxEditBodyBytes)
	req, images, err := parseEditImageRequest(r)
	if err != nil {
		writeParseError(w, err, fmt.Sprintf("each image must be at most %d MB", maxEditImageBytes>>20))
		return
	}
	img, err := s.webUseCase.EditImage(r.Context(), userID, req.ClientID, req.Prompt, images, req.Language, req.Model)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, s.imageDTO(r, *img))
}

func parseEditImageRequest(r *http.Request) (editImageRequest, []ports.ImageInput, error) {
	var req editImageRequest
	var images []ports.ImageInput
	if isMultipart(r) {
		if err := r.ParseMultipartForm(maxEditBodyBytes); err != nil {
			var maxBytes *http.MaxBytesError
			if errors.As(err, &maxBytes) {
				return req, nil, err
			}
			return req, nil, errors.New("invalid multipart form")
		}
		id, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("client_id")), 10, 64)
		if err != nil {
			return req, nil, errors.New("invalid client_id")
		}
		req.ClientID = id
		req.Prompt = r.FormValue("prompt")
		req.Language = r.FormValue("language")
		req.Model = r.FormValue("model")
		files := r.MultipartForm.File["image"]
		if len(files) > ports.MaxEditImages {
			return req, nil, fmt.Errorf("at most %d images are allowed", ports.MaxEditImages)
		}
		for _, fh := range files {
			data, err := readFormFile(fh, maxEditImageBytes)
			if err != nil {
				return req, nil, err
			}
			images = append(images, ports.ImageInput{Data: data, Filename: fh.Filename})
		}
		return req, images, nil
	}

	if err := decodeJSON(r, &req); err != nil {
		var maxBytes *http.MaxBytesError
		if errors.As(err, &maxBytes) {
			return req, nil, err
		}
		return req, nil, errors.New("invalid request body")
	}
	if len(req.ImagesBase64) > ports.MaxEditImages {
		return req, nil, fmt.Errorf("at most %d images are allowed", ports.MaxEditImages)
	}
	for _, b64 := range req.ImagesBase64 {
		data, err := decodeBase64File(b64, maxEditImageBytes)
		if err != nil {
			return req, nil, err
		}
		images = append(images, ports.ImageInput{Data: data})
	}
	return req, images, nil
}

// --- Upload media to a post draft ----------------------------------------

type uploadMediaRequest struct {
	FileBase64 string `json:"file_base64"`
}

type uploadMediaResponse struct {
	Kind  string    `json:"kind"`
	Image *mediaDTO `json:"image,omitempty"`
	Video *mediaDTO `json:"video,omitempty"`
}

// handleUploadPostMedia is the REST counterpart of the bot's "📤 Upload
// media" action. Accepts multipart/form-data (a "file" field) or JSON
// ({ "file_base64": "..." }).
func (s *Server) handleUploadPostMedia(w http.ResponseWriter, r *http.Request, userID int64) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid post id")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBodyBytes)
	data, err := parseUploadMediaRequest(r)
	if err != nil {
		writeParseError(w, err, fmt.Sprintf("file must be at most %d MB", maxUploadFileBytes>>20))
		return
	}
	media, err := s.webUseCase.UploadDraftMedia(r.Context(), userID, id, data)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	resp := uploadMediaResponse{}
	if media.Image != nil {
		dto := s.imageDTO(r, *media.Image)
		resp.Kind, resp.Image = "image", &dto
	} else {
		dto := s.videoDTO(r, *media.Video)
		resp.Kind, resp.Video = "video", &dto
	}
	writeJSON(w, http.StatusCreated, resp)
}

func parseUploadMediaRequest(r *http.Request) ([]byte, error) {
	if isMultipart(r) {
		if err := r.ParseMultipartForm(maxUploadBodyBytes); err != nil {
			var maxBytes *http.MaxBytesError
			if errors.As(err, &maxBytes) {
				return nil, err
			}
			return nil, errors.New("invalid multipart form")
		}
		files := r.MultipartForm.File["file"]
		if len(files) != 1 {
			return nil, errors.New("exactly one \"file\" field is required")
		}
		return readFormFile(files[0], maxUploadFileBytes)
	}
	var req uploadMediaRequest
	if err := decodeJSON(r, &req); err != nil {
		var maxBytes *http.MaxBytesError
		if errors.As(err, &maxBytes) {
			return nil, err
		}
		return nil, errors.New("invalid request body")
	}
	if strings.TrimSpace(req.FileBase64) == "" {
		return nil, errors.New("file_base64 is required")
	}
	return decodeBase64File(req.FileBase64, maxUploadFileBytes)
}
