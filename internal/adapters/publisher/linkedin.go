package publisher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
	"github.com/alexanderbkl/agentic-smm-bot/internal/textlimit"
)

const (
	defaultLinkedInBaseURL = "https://api.linkedin.com/rest"
	// defaultLinkedInAPIVersion is the LinkedIn-Version (YYYYMM) header
	// sent with every REST call. LinkedIn sunsets versions after about a
	// year, so it is configurable (LINKEDIN_API_VERSION).
	defaultLinkedInAPIVersion = "202610"

	maxLinkedInImageBytes = 50 << 20
	maxLinkedInVideoBytes = 1 << 30

	linkedInVideoPollInterval = 3 * time.Second
	linkedInVideoPollAttempts = 100
)

// LinkedInAdapter is the ports.SocialPublisher adapter for LinkedIn's
// versioned REST API (Posts, Images and Videos). Media is optional:
//   - text only: POST /rest/posts.
//   - image: POST /rest/images?action=initializeUpload, PUT the bytes to the
//     returned uploadUrl, then reference the urn:li:image in the post.
//   - video: POST /rest/videos?action=initializeUpload, PUT each part
//     LinkedIn lists in uploadInstructions (4 MiB ranges), collecting the
//     ETag headers, POST ?action=finalizeUpload, poll until the video is
//     AVAILABLE, then reference the urn:li:video in the post.
//
// LinkedIn cannot pull media from a URL, so the adapter downloads
// opts.ImageURL/opts.VideoURL itself before uploading.
type LinkedInAdapter struct {
	httpClient   *http.Client
	baseURL      string
	apiVersion   string
	pollInterval time.Duration
	pollAttempts int
	now          func() time.Time
}

// NewLinkedInAdapter builds a LinkedInAdapter. An empty apiVersion falls
// back to defaultLinkedInAPIVersion.
func NewLinkedInAdapter(apiVersion string) *LinkedInAdapter {
	if apiVersion == "" {
		apiVersion = defaultLinkedInAPIVersion
	}
	return &LinkedInAdapter{
		// Uploads of multi-megabyte parts need more than the 30s the other
		// adapters use for small JSON calls.
		httpClient:   &http.Client{Timeout: 5 * time.Minute},
		baseURL:      defaultLinkedInBaseURL,
		apiVersion:   apiVersion,
		pollInterval: linkedInVideoPollInterval,
		pollAttempts: linkedInVideoPollAttempts,
		now:          time.Now,
	}
}

// PublishPost implements ports.SocialPublisher: it uploads any media, then
// creates a PUBLIC post authored by the client's person URN with
// opts.Caption as commentary. It returns the created post URN.
func (a *LinkedInAdapter) PublishPost(ctx context.Context, client *domain.Client, opts ports.PublishOptions) (string, error) {
	if client == nil || !client.HasLinkedInCredentials() {
		return "", fmt.Errorf("client missing linkedin credentials")
	}
	if client.LinkedInTokenExpiresAt != nil && !client.LinkedInTokenExpiresAt.After(a.now()) {
		return "", fmt.Errorf("%w: linkedin access token expired at %s", ports.ErrPublisherAuthExpired, client.LinkedInTokenExpiresAt.UTC().Format(time.RFC3339))
	}
	author := *client.LinkedInPersonURN
	token := *client.LinkedInAccessToken

	var mediaURN string
	var err error
	switch {
	case opts.VideoURL != "":
		mediaURN, err = a.uploadVideo(ctx, token, author, opts.VideoURL)
		if err != nil {
			return "", fmt.Errorf("failed to upload linkedin video: %w", err)
		}
	case opts.ImageURL != "":
		mediaURN, err = a.uploadImage(ctx, token, author, opts.ImageURL)
		if err != nil {
			return "", fmt.Errorf("failed to upload linkedin image: %w", err)
		}
	}

	postURN, err := a.createPost(ctx, token, author, opts.Caption, mediaURN)
	if err != nil {
		return "", fmt.Errorf("failed to create linkedin post: %w", err)
	}
	return postURN, nil
}

// uploadImage performs the initializeUpload + PUT flow and returns the
// urn:li:image identifier.
func (a *LinkedInAdapter) uploadImage(ctx context.Context, token, owner, imageURL string) (string, error) {
	data, err := a.downloadBytes(ctx, imageURL, maxLinkedInImageBytes)
	if err != nil {
		return "", err
	}

	var init struct {
		Value struct {
			UploadURL string `json:"uploadUrl"`
			Image     string `json:"image"`
		} `json:"value"`
	}
	body := map[string]any{"initializeUploadRequest": map[string]any{"owner": owner}}
	if _, err := a.doJSON(ctx, http.MethodPost, a.baseURL+"/images?action=initializeUpload", token, body, &init); err != nil {
		return "", fmt.Errorf("initialize image upload: %w", err)
	}
	if init.Value.UploadURL == "" || init.Value.Image == "" {
		return "", errors.New("linkedin did not return an image uploadUrl/urn")
	}

	if _, err := a.putBinary(ctx, init.Value.UploadURL, token, data); err != nil {
		return "", fmt.Errorf("upload image bytes: %w", err)
	}
	return init.Value.Image, nil
}

// uploadVideo downloads the video to a temp file, uploads it in 4 MiB
// parts, finalizes the upload and waits until LinkedIn marks it AVAILABLE.
func (a *LinkedInAdapter) uploadVideo(ctx context.Context, token, owner, videoURL string) (string, error) {
	file, size, err := a.downloadToTemp(ctx, videoURL, maxLinkedInVideoBytes)
	if err != nil {
		return "", err
	}
	defer func() {
		file.Close()
		os.Remove(file.Name())
	}()

	var init struct {
		Value struct {
			Video              string `json:"video"`
			UploadToken        string `json:"uploadToken"`
			UploadInstructions []struct {
				UploadURL string `json:"uploadUrl"`
				FirstByte int64  `json:"firstByte"`
				LastByte  int64  `json:"lastByte"`
			} `json:"uploadInstructions"`
		} `json:"value"`
	}
	body := map[string]any{"initializeUploadRequest": map[string]any{
		"owner":           owner,
		"fileSizeBytes":   size,
		"uploadCaptions":  false,
		"uploadThumbnail": false,
	}}
	if _, err := a.doJSON(ctx, http.MethodPost, a.baseURL+"/videos?action=initializeUpload", token, body, &init); err != nil {
		return "", fmt.Errorf("initialize video upload: %w", err)
	}
	if init.Value.Video == "" || len(init.Value.UploadInstructions) == 0 {
		return "", errors.New("linkedin did not return a video urn/uploadInstructions")
	}

	etags := make([]string, 0, len(init.Value.UploadInstructions))
	for i, part := range init.Value.UploadInstructions {
		length := part.LastByte - part.FirstByte + 1
		if part.FirstByte < 0 || length <= 0 || part.LastByte >= size {
			return "", fmt.Errorf("linkedin returned invalid upload range %d-%d for part %d", part.FirstByte, part.LastByte, i)
		}
		chunk := make([]byte, length)
		if _, err := file.ReadAt(chunk, part.FirstByte); err != nil && !(errors.Is(err, io.EOF) && int64(len(chunk)) == length) {
			return "", fmt.Errorf("read video part %d: %w", i, err)
		}
		etag, err := a.putBinary(ctx, part.UploadURL, token, chunk)
		if err != nil {
			return "", fmt.Errorf("upload video part %d: %w", i, err)
		}
		if etag == "" {
			return "", fmt.Errorf("linkedin returned no ETag for video part %d", i)
		}
		etags = append(etags, etag)
	}

	finalize := map[string]any{"finalizeUploadRequest": map[string]any{
		"video":           init.Value.Video,
		"uploadToken":     init.Value.UploadToken,
		"uploadedPartIds": etags,
	}}
	if _, err := a.doJSON(ctx, http.MethodPost, a.baseURL+"/videos?action=finalizeUpload", token, finalize, nil); err != nil {
		return "", fmt.Errorf("finalize video upload: %w", err)
	}

	if err := a.waitUntilVideoAvailable(ctx, token, init.Value.Video); err != nil {
		return "", err
	}
	return init.Value.Video, nil
}

// waitUntilVideoAvailable polls GET /videos/{urn} until the status is
// AVAILABLE, failing on PROCESSING_FAILED or when the budget runs out.
func (a *LinkedInAdapter) waitUntilVideoAvailable(ctx context.Context, token, videoURN string) error {
	endpoint := a.baseURL + "/videos/" + url.PathEscape(videoURN)
	for attempt := 0; attempt < a.pollAttempts; attempt++ {
		var out struct {
			Status string `json:"status"`
		}
		if _, err := a.doJSON(ctx, http.MethodGet, endpoint, token, nil, &out); err != nil {
			return fmt.Errorf("check video status: %w", err)
		}
		switch out.Status {
		case "AVAILABLE":
			return nil
		case "PROCESSING_FAILED":
			return fmt.Errorf("linkedin video processing failed for %s", videoURN)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(a.pollInterval):
		}
	}
	return fmt.Errorf("timed out waiting for linkedin video %s to become available", videoURN)
}

// createPost performs POST /posts and returns the new post URN taken from
// the x-restli-id response header.
func (a *LinkedInAdapter) createPost(ctx context.Context, token, author, caption, mediaURN string) (string, error) {
	commentary := escapeLinkedInCommentary(textlimit.Truncate(strings.TrimSpace(caption), textlimit.LinkedInPost))
	if commentary == "" && mediaURN == "" {
		return "", errors.New("linkedin post needs a caption or media")
	}
	body := map[string]any{
		"author":     author,
		"commentary": commentary,
		"visibility": "PUBLIC",
		"distribution": map[string]any{
			"feedDistribution":               "MAIN_FEED",
			"targetEntities":                 []any{},
			"thirdPartyDistributionChannels": []any{},
		},
		"lifecycleState":            "PUBLISHED",
		"isReshareDisabledByAuthor": false,
	}
	if mediaURN != "" {
		body["content"] = map[string]any{"media": map[string]any{"id": mediaURN}}
	}

	header, err := a.doJSON(ctx, http.MethodPost, a.baseURL+"/posts", token, body, nil)
	if err != nil {
		return "", err
	}
	id := header.Get("x-restli-id")
	if id == "" {
		return "", errors.New("linkedin did not return a post id (x-restli-id header)")
	}
	return id, nil
}

// linkedInReserved are the characters LinkedIn's "little text format"
// treats as markup in commentary; unescaped they truncate or reject the
// post. '#' is deliberately left alone so plain hashtags still render.
const linkedInReserved = `\|{}@[]()<>*_~`

func escapeLinkedInCommentary(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x80 && strings.ContainsRune(linkedInReserved, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// doJSON sends an authenticated, versioned REST call, decoding a JSON
// response into out when it is non-nil and the body is non-empty. It
// returns the response headers.
func (a *LinkedInAdapter) doJSON(ctx context.Context, method, endpoint, token string, body any, out any) (http.Header, error) {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal linkedin request: %w", err)
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, fmt.Errorf("build linkedin request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("LinkedIn-Version", a.apiVersion)
	req.Header.Set("X-Restli-Protocol-Version", "2.0.0")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call linkedin api: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read linkedin response: %w", err)
	}
	if err := linkedInStatusError(resp.StatusCode, respBody); err != nil {
		return nil, err
	}
	if out != nil && len(bytes.TrimSpace(respBody)) > 0 {
		if err := json.Unmarshal(respBody, out); err != nil {
			return nil, fmt.Errorf("decode linkedin response: %w", err)
		}
	}
	return resp.Header, nil
}

// putBinary uploads raw bytes to a LinkedIn pre-signed upload URL and
// returns the ETag response header.
func (a *LinkedInAdapter) putBinary(ctx context.Context, uploadURL, token string, data []byte) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("build linkedin upload request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/octet-stream")

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("upload to linkedin: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err := linkedInStatusError(resp.StatusCode, respBody); err != nil {
		return "", err
	}
	return resp.Header.Get("ETag"), nil
}

func linkedInStatusError(status int, body []byte) error {
	if status < 300 {
		return nil
	}
	if status == http.StatusUnauthorized {
		return fmt.Errorf("%w: linkedin api returned status %d: %s", ports.ErrPublisherAuthExpired, status, string(body))
	}
	return fmt.Errorf("linkedin api returned status %d: %s", status, string(body))
}

func (a *LinkedInAdapter) openMedia(ctx context.Context, mediaURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, mediaURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build media download request: %w", err)
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download media: %w", err)
	}
	if resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, fmt.Errorf("download media returned status %d", resp.StatusCode)
	}
	return resp, nil
}

func (a *LinkedInAdapter) downloadBytes(ctx context.Context, mediaURL string, limit int64) ([]byte, error) {
	resp, err := a.openMedia(ctx, mediaURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read media: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("media larger than %d bytes", limit)
	}
	if len(data) == 0 {
		return nil, errors.New("downloaded media is empty")
	}
	return data, nil
}

func (a *LinkedInAdapter) downloadToTemp(ctx context.Context, mediaURL string, limit int64) (*os.File, int64, error) {
	resp, err := a.openMedia(ctx, mediaURL)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	file, err := os.CreateTemp("", "linkedin-video-*.mp4")
	if err != nil {
		return nil, 0, fmt.Errorf("create temp file: %w", err)
	}
	size, err := io.Copy(file, io.LimitReader(resp.Body, limit+1))
	if err == nil && size > limit {
		err = fmt.Errorf("media larger than %d bytes", limit)
	}
	if err == nil && size == 0 {
		err = errors.New("downloaded media is empty")
	}
	if err != nil {
		file.Close()
		os.Remove(file.Name())
		return nil, 0, fmt.Errorf("download media: %w", err)
	}
	return file, size, nil
}
