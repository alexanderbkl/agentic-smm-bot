package publisher

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// TikTok's PULL_FROM_URL source refuses any URL whose domain has not been
// verified in the developer portal, with:
//
//	403 {"error":{"code":"url_ownership_unverified", ...}}
//
// The generated clips live in object storage on a domain TikTok will never
// verify, so every publish failed at the first call. FILE_UPLOAD sends the
// bytes to the upload URL TikTok returns instead, which has no such
// requirement and works with any storage.

const (
	// tiktokChunkMin/tiktokChunkMax are TikTok's bounds for one chunk.
	tiktokChunkMin = 5 << 20  // 5 MB
	tiktokChunkMax = 64 << 20 // 64 MB
	// tiktokMultiChunkSize is the chunk size used for videos larger than
	// tiktokChunkMax.
	tiktokMultiChunkSize = 10 << 20
)

// tiktokUploadPlan returns the chunk_size and total_chunk_count TikTok expects
// for a video of size bytes. A file at or below 64 MB goes in one chunk; the
// API allows chunk_size == video_size in that case (and requires it below the
// 5 MB minimum).
func tiktokUploadPlan(size int) (chunkSize, chunks int) {
	if size <= tiktokChunkMax {
		return size, 1
	}
	chunkSize = tiktokMultiChunkSize
	chunks = (size + chunkSize - 1) / chunkSize
	return chunkSize, chunks
}

// initFileUpload registers a FILE_UPLOAD post and returns the publish_id and
// the URL the bytes must be PUT to.
func (a *TikTokAdapter) initFileUpload(ctx context.Context, accessToken string, postInfo map[string]any, data []byte) (publishID, uploadURL string, err error) {
	chunkSize, chunks := tiktokUploadPlan(len(data))
	body := map[string]any{
		"post_info": postInfo,
		"source_info": map[string]any{
			"source":            "FILE_UPLOAD",
			"video_size":        len(data),
			"chunk_size":        chunkSize,
			"total_chunk_count": chunks,
		},
	}

	var out struct {
		Data struct {
			PublishID string `json:"publish_id"`
			UploadURL string `json:"upload_url"`
		} `json:"data"`
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	endpoint := fmt.Sprintf("%s/post/publish/video/init/", a.baseURL)
	if err := a.doJSON(ctx, endpoint, accessToken, body, &out); err != nil {
		return "", "", err
	}
	if out.Error.Code != "" && out.Error.Code != "ok" {
		return "", "", &TikTokAPIError{Code: out.Error.Code, Message: out.Error.Message, Endpoint: "post/publish/video/init"}
	}
	if out.Data.PublishID == "" || out.Data.UploadURL == "" {
		return "", "", fmt.Errorf("tiktok did not return a publish_id and upload_url")
	}
	return out.Data.PublishID, out.Data.UploadURL, nil
}

// uploadChunks PUTs data to uploadURL in the chunks the init call declared.
// TikTok requires Content-Range on every request and the exact chunk sizes it
// was told about.
func (a *TikTokAdapter) uploadChunks(ctx context.Context, uploadURL string, data []byte) error {
	chunkSize, chunks := tiktokUploadPlan(len(data))
	total := len(data)

	for i := 0; i < chunks; i++ {
		start := i * chunkSize
		end := start + chunkSize
		if end > total {
			end = total
		}
		chunk := data[start:end]

		req, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, bytes.NewReader(chunk))
		if err != nil {
			return fmt.Errorf("build tiktok upload request: %w", err)
		}
		req.ContentLength = int64(len(chunk))
		req.Header.Set("Content-Type", "video/mp4")
		req.Header.Set("Content-Length", strconv.Itoa(len(chunk)))
		req.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end-1, total))

		resp, err := a.httpClient.Do(req)
		if err != nil {
			return fmt.Errorf("upload tiktok chunk %d/%d: %w", i+1, chunks, err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("upload tiktok chunk %d/%d returned status %d: %s",
				i+1, chunks, resp.StatusCode, string(body))
		}
	}
	return nil
}

// publishFromData publishes a video straight from its bytes: init FILE_UPLOAD,
// PUT the chunks, then poll until TikTok reports it published.
func (a *TikTokAdapter) publishFromData(ctx context.Context, client *domain.Client, accessToken string, postInfo map[string]any, data []byte) (string, error) {
	publishID, uploadURL, err := a.initFileUpload(ctx, accessToken, postInfo, data)
	if err != nil {
		return "", err
	}
	if err := a.uploadChunks(ctx, uploadURL, data); err != nil {
		return "", err
	}
	if err := a.waitUntilPublished(ctx, accessToken, publishID); err != nil {
		return "", err
	}
	return publishID, nil
}
