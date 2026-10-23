package publisher

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
	"github.com/alexanderbkl/agentic-smm-bot/internal/textlimit"
)

// defaultTikTokBaseURL is TikTok's Content Posting API v2 base
// (https://developers.tiktok.com/doc/content-posting-api-reference-direct-post).
const defaultTikTokBaseURL = "https://open.tiktokapis.com/v2"

// tiktokPollInterval/tiktokPollAttempts bound how long PublishPost waits
// for TikTok to finish downloading+processing the submitted video before
// giving up, mirroring InstagramAdapter's containerPollInterval/Attempts.
// TikTok's own docs note that PULL_FROM_URL downloads can take a while
// depending on the source video's size/host, so a generous budget (up to
// ~4.5 minutes) is used.
const (
	tiktokPollInterval = 3 * time.Second
	tiktokPollAttempts = 90
)

// TikTokAdapter is the ports.SocialPublisher adapter for TikTok's Content
// Posting API. Like InstagramAdapter, publishing is a "submit then poll"
// flow:
//  1. POST /post/publish/video/init/ with the video's publicly reachable
//     URL (PULL_FROM_URL source), plus the caption as the post's title/
//     description. TikTok responds with a publish_id it will process
//     asynchronously.
//  2. Poll POST /post/publish/status/fetch/ with that publish_id until
//     TikTok reports the post as published (or failed), mirroring
//     InstagramAdapter's container-processing poll.
//
// Only video publishing is supported (TikTok's direct-post API is
// video-first); PublishPost returns an error for image-only
// ports.PublishOptions.
type TikTokAdapter struct {
	httpClient *http.Client
	baseURL    string
	refresher  TikTokTokenRefresher
}

// TikTokTokenRefresher renews a client's expired TikTok access token (and
// persists it), updating the passed client in place. Optional.
type TikTokTokenRefresher interface {
	RefreshClient(ctx context.Context, client *domain.Client) error
}

// SetTokenRefresher enables automatic access-token refresh before
// publishing.
func (a *TikTokAdapter) SetTokenRefresher(r TikTokTokenRefresher) {
	a.refresher = r
}

// NewTikTokAdapter builds a TikTokAdapter.
func NewTikTokAdapter() *TikTokAdapter {
	return &TikTokAdapter{
		httpClient: &http.Client{Timeout: 30 * time.Second},
		baseURL:    defaultTikTokBaseURL,
	}
}

// PublishPost implements ports.SocialPublisher by initializing a
// PULL_FROM_URL video post from opts.VideoURL/opts.Caption, then polling
// TikTok until it reports the post as published. It returns TikTok's
// publish_id, the platform's identifier for the created post.
func (a *TikTokAdapter) PublishPost(ctx context.Context, client *domain.Client, opts ports.PublishOptions) (string, error) {
	if client == nil || !client.HasTikTokCredentials() {
		return "", fmt.Errorf("client missing tiktok credentials")
	}
	if opts.VideoURL == "" {
		return "", fmt.Errorf("tiktok publishing requires a video URL: TikTok's Content Posting API is video-only")
	}

	if a.refresher != nil {
		if err := a.refresher.RefreshClient(ctx, client); err != nil {
			return "", fmt.Errorf("failed to refresh tiktok access token: %w", err)
		}
	}
	accessToken := *client.TikTokAccessToken

	publishID, err := a.initVideoPost(ctx, accessToken, opts)
	if err != nil {
		return "", fmt.Errorf("failed to init tiktok video post: %w", err)
	}

	if err := a.waitUntilPublished(ctx, accessToken, publishID); err != nil {
		return "", fmt.Errorf("failed waiting for tiktok post to publish: %w", err)
	}

	return publishID, nil
}

// initVideoPost performs POST /post/publish/video/init/, returning the
// resulting publish_id TikTok will process asynchronously.
func (a *TikTokAdapter) initVideoPost(ctx context.Context, accessToken string, opts ports.PublishOptions) (string, error) {
	body := map[string]any{
		"post_info": map[string]any{
			"title":                    textlimit.TruncateUTF16(opts.Caption, textlimit.TikTokTitle),
			"privacy_level":            "SELF_ONLY",
			"disable_duet":             false,
			"disable_comment":          false,
			"disable_stitch":           false,
			"video_cover_timestamp_ms": 1000,
		},
		"source_info": map[string]any{
			"source":    "PULL_FROM_URL",
			"video_url": opts.VideoURL,
		},
	}

	endpoint := fmt.Sprintf("%s/post/publish/video/init/", a.baseURL)

	var out struct {
		Data struct {
			PublishID string `json:"publish_id"`
		} `json:"data"`
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := a.doJSON(ctx, endpoint, accessToken, body, &out); err != nil {
		return "", err
	}
	if out.Error.Code != "" && out.Error.Code != "ok" {
		return "", fmt.Errorf("tiktok init returned error %s: %s", out.Error.Code, out.Error.Message)
	}
	if out.Data.PublishID == "" {
		return "", fmt.Errorf("tiktok did not return a publish_id")
	}
	return out.Data.PublishID, nil
}

// waitUntilPublished performs the status check: it polls
// /post/publish/status/fetch/ with publishID until TikTok reports the
// post as PUBLISH_COMPLETE, or returns an error if it fails or times out
// while still PROCESSING/SEND_TO_USER_INBOX.
func (a *TikTokAdapter) waitUntilPublished(ctx context.Context, accessToken, publishID string) error {
	endpoint := fmt.Sprintf("%s/post/publish/status/fetch/", a.baseURL)

	for attempt := 0; attempt < tiktokPollAttempts; attempt++ {
		var status struct {
			Data struct {
				Status     string `json:"status"`
				FailReason string `json:"fail_reason"`
			} `json:"data"`
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}

		body := map[string]any{"publish_id": publishID}
		if err := a.doJSON(ctx, endpoint, accessToken, body, &status); err != nil {
			return err
		}
		if status.Error.Code != "" && status.Error.Code != "ok" {
			return fmt.Errorf("tiktok status check returned error %s: %s", status.Error.Code, status.Error.Message)
		}

		switch status.Data.Status {
		case "PUBLISH_COMPLETE":
			return nil
		case "FAILED":
			return fmt.Errorf("tiktok post processing failed: %s", status.Data.FailReason)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(tiktokPollInterval):
		}
	}

	return fmt.Errorf("timed out waiting for tiktok post %s to publish", publishID)
}

func (a *TikTokAdapter) doJSON(ctx context.Context, endpoint, accessToken string, body map[string]any, out interface{}) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("marshal tiktok request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("build tiktok request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("call tiktok content posting api: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read tiktok response: %w", err)
	}

	if resp.StatusCode >= 300 {
		return fmt.Errorf("tiktok content posting api returned status %d: %s", resp.StatusCode, string(respBody))
	}

	if err := json.Unmarshal(respBody, out); err != nil {
		return fmt.Errorf("decode tiktok response: %w", err)
	}
	return nil
}
