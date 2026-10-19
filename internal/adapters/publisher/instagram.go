// Package publisher contains ports.SocialPublisher adapters for publishing
// generated posts to social platforms.
package publisher

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
	"github.com/alexanderbkl/agentic-smm-bot/internal/textlimit"
)

// defaultGraphAPIVersion is used when no explicit version is configured.
const defaultGraphAPIVersion = "v19.0"

// mediaTypeReels is the Graph API media_type value that publishes a video
// container as an Instagram Reel rather than a feed image post.
const mediaTypeReels = "REELS"

// containerPollInterval/containerPollAttempts bound how long PublishPost
// waits for Meta to finish processing an uploaded image before giving up.
// videoContainerPollAttempts is larger since Reels take noticeably longer
// than images to finish processing on Meta's side.
const (
	containerPollInterval      = 2 * time.Second
	containerPollAttempts      = 15
	videoContainerPollAttempts = 90
)

// InstagramAdapter is the ports.SocialPublisher adapter for Meta's
// Instagram Graph API. Publishing is a two-step "container" flow:
//  1. Create a media container from a public image URL + caption.
//  2. Poll the container until Meta finishes processing it, then publish
//     it, which returns the final published media ID.
type InstagramAdapter struct {
	httpClient *http.Client
	baseURL    string
}

// NewInstagramAdapter builds an InstagramAdapter. apiVersion selects the
// Graph API version (e.g. "v19.0"); an empty string falls back to
// defaultGraphAPIVersion.
func NewInstagramAdapter(apiVersion string) *InstagramAdapter {
	if apiVersion == "" {
		apiVersion = defaultGraphAPIVersion
	}
	return &InstagramAdapter{
		httpClient: &http.Client{Timeout: 30 * time.Second},
		baseURL:    fmt.Sprintf("https://graph.instagram.com/%s", apiVersion),
	}
}

// PublishPost implements ports.SocialPublisher by creating a media
// container from opts.ImageURL/opts.VideoURL/opts.Caption, waiting for Meta
// to finish processing it, and publishing it. It returns the published
// media ID. When opts.VideoURL is set, the container is created as an
// Instagram Reel rather than a feed image post.
func (a *InstagramAdapter) PublishPost(ctx context.Context, client *domain.Client, opts ports.PublishOptions) (string, error) {
	if client == nil || !client.HasInstagramCredentials() {
		return "", fmt.Errorf("client missing instagram credentials")
	}
	isVideo := opts.VideoURL != ""
	if !isVideo && opts.ImageURL == "" {
		return "", fmt.Errorf("publish options missing image or video URL")
	}

	accountID := *client.InstagramAccountID
	accessToken := *client.InstagramAccessToken

	containerID, err := a.createContainer(ctx, accountID, accessToken, opts)
	if err != nil {
		return "", fmt.Errorf("failed to create IG container: %w", err)
	}

	if err := a.waitUntilReady(ctx, containerID, accessToken, isVideo); err != nil {
		return "", fmt.Errorf("failed waiting for IG container: %w", err)
	}

	mediaID, err := a.publishContainer(ctx, accountID, accessToken, containerID)
	if err != nil {
		return "", fmt.Errorf("failed to publish IG container: %w", err)
	}

	return mediaID, nil
}

// createContainer performs Step A: POST /{ig-user-id}/media, returning the
// resulting container ID. When opts.VideoURL is set it creates a REELS
// container (media_type=REELS + video_url); otherwise it creates a regular
// image container (image_url), as before.
func (a *InstagramAdapter) createContainer(ctx context.Context, accountID, accessToken string, opts ports.PublishOptions) (string, error) {
	form := url.Values{}
	if opts.VideoURL != "" {
		form.Set("media_type", mediaTypeReels)
		form.Set("video_url", opts.VideoURL)
	} else {
		form.Set("image_url", opts.ImageURL)
	}
	form.Set("caption", textlimit.TruncateUTF16(opts.Caption, textlimit.InstagramCaption))
	form.Set("access_token", accessToken)

	endpoint := fmt.Sprintf("%s/%s/media", a.baseURL, accountID)

	var out struct {
		ID string `json:"id"`
	}
	if err := a.doForm(ctx, endpoint, form, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", fmt.Errorf("instagram did not return a container id")
	}
	return out.ID, nil
}

// waitUntilReady performs Step B's status check: it polls
// /{container-id}?fields=status_code until Meta reports the container as
// FINISHED (ready to publish), or returns an error if it errors out or
// times out while still IN_PROGRESS. Video (Reel) containers are given
// more poll attempts than image containers, since Meta takes noticeably
// longer to process video.
func (a *InstagramAdapter) waitUntilReady(ctx context.Context, containerID, accessToken string, isVideo bool) error {
	endpoint := fmt.Sprintf("%s/%s", a.baseURL, containerID)

	maxAttempts := containerPollAttempts
	if isVideo {
		maxAttempts = videoContainerPollAttempts
	}

	for attempt := 0; attempt < maxAttempts; attempt++ {
		var status struct {
			StatusCode string `json:"status_code"`
			Status     string `json:"status"`
		}

		query := url.Values{}
		query.Set("fields", "status_code")
		query.Set("access_token", accessToken)

		if err := a.doGet(ctx, endpoint+"?"+query.Encode(), &status); err != nil {
			return err
		}

		switch status.StatusCode {
		case "FINISHED":
			return nil
		case "ERROR", "EXPIRED":
			return fmt.Errorf("instagram container processing failed: %s (%s)", status.StatusCode, status.Status)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(containerPollInterval):
		}
	}

	return fmt.Errorf("timed out waiting for instagram container %s to finish processing", containerID)
}

// publishContainer performs Step B's publish call: POST
// /{ig-user-id}/media_publish with the container ID, returning the
// published media's ID.
func (a *InstagramAdapter) publishContainer(ctx context.Context, accountID, accessToken, containerID string) (string, error) {
	form := url.Values{}
	form.Set("creation_id", containerID)
	form.Set("access_token", accessToken)

	endpoint := fmt.Sprintf("%s/%s/media_publish", a.baseURL, accountID)

	var out struct {
		ID string `json:"id"`
	}
	if err := a.doForm(ctx, endpoint, form, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", fmt.Errorf("instagram did not return a published media id")
	}
	return out.ID, nil
}

func (a *InstagramAdapter) doForm(ctx context.Context, endpoint string, form url.Values, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewBufferString(form.Encode()))
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return a.do(req, out)
}

func (a *InstagramAdapter) doGet(ctx context.Context, endpoint string, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	return a.do(req, out)
}

func (a *InstagramAdapter) do(req *http.Request, out interface{}) error {
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("call instagram graph api: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read instagram graph api response: %w", err)
	}

	if resp.StatusCode >= 300 {
		var apiErr struct {
			Error struct {
				Code int `json:"code"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &apiErr) == nil && (apiErr.Error.Code == 190 || resp.StatusCode == http.StatusUnauthorized) {
			return fmt.Errorf("%w: instagram graph api returned status %d: %s", ports.ErrPublisherAuthExpired, resp.StatusCode, string(body))
		}
		return fmt.Errorf("instagram graph api returned status %d: %s", resp.StatusCode, string(body))
	}

	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode instagram graph api response: %w", err)
	}
	return nil
}
