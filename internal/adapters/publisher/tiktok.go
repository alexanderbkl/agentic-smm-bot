package publisher

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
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
	// privacyLevel is sent as post_info.privacy_level. An unaudited TikTok
	// client may only post SELF_ONLY (private); override with
	// TIKTOK_PRIVACY_LEVEL once the app is audited (PUBLIC_TO_EVERYONE,
	// MUTUAL_FOLLOW_FRIENDS, FOLLOWER_OF_CREATOR).
	privacyLevel string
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
	level := os.Getenv("TIKTOK_PRIVACY_LEVEL")
	if level == "" {
		// An audited app may post publicly; an unaudited one is rejected with
		// privacy_level errors and PublishPost retries as SELF_ONLY, so start
		// from the value that actually produces a visible post.
		level = "PUBLIC_TO_EVERYONE"
	}
	return &TikTokAdapter{
		httpClient:   &http.Client{Timeout: 30 * time.Second},
		baseURL:      defaultTikTokBaseURL,
		privacyLevel: level,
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
	if opts.VideoURL == "" && len(opts.VideoData) == 0 {
		return "", fmt.Errorf("tiktok publishing requires a video: TikTok's Content Posting API is video-only")
	}

	if a.refresher != nil {
		if err := a.refresher.RefreshClient(ctx, client); err != nil {
			return "", fmt.Errorf("failed to refresh tiktok access token: %w", err)
		}
	}
	accessToken := *client.TikTokAccessToken

	publish := func(level string) (string, error) {
		// Prefer a direct upload: PULL_FROM_URL only works for domains verified
		// in the TikTok developer portal, and the generated clips live on object
		// storage (see tiktok_upload.go).
		if len(opts.VideoData) > 0 {
			publishID, err := a.publishFromData(ctx, client, accessToken, a.postInfo(opts.Caption, level), opts.VideoData)
			if err != nil {
				return "", fmt.Errorf("failed to upload video to tiktok: %w", err)
			}
			return publishID, nil
		}

		publishID, err := a.initVideoPost(ctx, accessToken, opts, level)
		if err != nil {
			return "", fmt.Errorf("failed to init tiktok video post: %w", err)
		}
		if err := a.waitUntilPublished(ctx, accessToken, publishID); err != nil {
			return "", fmt.Errorf("failed waiting for tiktok post to publish: %w", err)
		}
		return publishID, nil
	}

	level := a.privacyLevel
	publishID, err := publish(level)
	if err == nil || !isPrivacyRejection(err) || level == "SELF_ONLY" {
		return publishID, err
	}

	// The app is not audited for public posting, so TikTok refuses the public
	// level. Publish privately rather than failing the request outright, and
	// return PrivateVisibilityError so the caller tells the user the post
	// exists but only they can see it. The level is a local: mutating the
	// adapter field made every later client publish as SELF_ONLY too.
	log.Printf("tiktok: privacy_level %q rejected, retrying as SELF_ONLY: %v", level, err)
	id, retryErr := publish("SELF_ONLY")
	if retryErr != nil {
		return id, retryErr
	}
	return id, &ports.PrivateVisibilityError{Platform: "TikTok", Visibility: "SELF_ONLY"}
}

// isPrivacyRejection reports whether TikTok refused the post because of
// post_info.privacy_level (unaudited client, or a value the account cannot use).
func isPrivacyRejection(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "privacy_level") || strings.Contains(msg, "unaudited")
}

// initVideoPost performs POST /post/publish/video/init/, returning the
// resulting publish_id TikTok will process asynchronously.
// postInfo builds the post_info block shared by both upload sources.
func (a *TikTokAdapter) postInfo(caption, level string) map[string]any {
	return map[string]any{
		"title":                    textlimit.TruncateUTF16(caption, textlimit.TikTokTitle),
		"privacy_level":            level,
		"disable_duet":             false,
		"disable_comment":          false,
		"disable_stitch":           false,
		"video_cover_timestamp_ms": 1000,
	}
}

func (a *TikTokAdapter) initVideoPost(ctx context.Context, accessToken string, opts ports.PublishOptions, level string) (string, error) {
	body := map[string]any{
		"post_info": a.postInfo(opts.Caption, level),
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
		return "", &TikTokAPIError{Code: out.Error.Code, Message: out.Error.Message, Endpoint: "post/publish/video/init"}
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
			return &TikTokAPIError{Code: status.Error.Code, Message: status.Error.Message, Endpoint: "post/publish/status/fetch"}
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
		// TikTok puts the business error in the body even on 4xx; decode it so
		// callers get a code they can act on instead of a JSON blob.
		var apiErr struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if jsonErr := json.Unmarshal(respBody, &apiErr); jsonErr == nil && apiErr.Error.Code != "" {
			return &TikTokAPIError{
				Code:     apiErr.Error.Code,
				Message:  fmt.Sprintf("%s (status %d)", apiErr.Error.Message, resp.StatusCode),
				Endpoint: endpoint,
			}
		}
		return fmt.Errorf("tiktok content posting api returned status %d: %s", resp.StatusCode, string(respBody))
	}

	if err := json.Unmarshal(respBody, out); err != nil {
		return fmt.Errorf("decode tiktok response: %w", err)
	}
	return nil
}
