// Package video contains ports.VideoProvider adapters for turning a
// previously generated image into a short motion video.
package video

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// defaultFalBaseURL is fal.ai's queue-based async REST API base, documented
// at https://fal.ai/docs (queue.fal.run/{model_id} submits a job; the
// returned status_url/response_url are polled/fetched from the same host).
const defaultFalBaseURL = "https://queue.fal.run"

// defaultWanModel is fal.ai's Wan 2.5 image-to-video model endpoint.
const defaultWanModel = "fal-ai/wan-25-preview/image-to-video"

// defaultNegativePrompt steers Wan 2.5 away from common AI video motion
// artifacts (warping, flicker, extra limbs, ...).
const defaultNegativePrompt = "low resolution, error, worst quality, low quality, defects, distorted motion, flicker, warping"

// pollInterval/pollAttempts bound how long GenerateVideo waits for fal.ai
// to finish rendering a clip before giving up. Video generation typically
// takes 15-45 seconds; 3s * 60 attempts allows up to 3 minutes, generously
// covering slower queue/render times without hanging forever.
const (
	pollInterval = 3 * time.Second
	pollAttempts = 60
)

// downloadTimeout bounds the final video-download request. It is
// intentionally much larger than the timeout used for the small JSON
// submit/poll/fetch calls: a 5-10s clip at up to 1080p can be several MB,
// and http.Client's Timeout covers the entire round trip including
// reading the response body, so a short timeout risks aborting an
// otherwise-successful download on a slow connection.
const downloadTimeout = 3 * time.Minute

// FalWan25Provider is the ports.VideoProvider adapter for fal.ai's Wan 2.5
// image-to-video model. It implements fal.ai's queue REST contract
// directly (submit -> poll status -> fetch result -> download), since
// video generation is asynchronous and typically takes 15-45 seconds.
//
// This bot has no inbound public HTTP server (Telegram updates are
// long-polled, not webhook-delivered), so rather than standing up a new
// webhook receiver for fal.ai's optional fal_webhook callback, this
// adapter polls synchronously, matching the existing DALL-E/Instagram
// adapters' blocking-call-inside-a-callback-handler pattern.
type FalWan25Provider struct {
	httpClient *http.Client
	// downloadClient is used only for the final video download, which can
	// take much longer than the small JSON submit/poll/fetch calls above.
	downloadClient *http.Client
	apiKey         string
	model          string
	resolution     string
	duration       string
	baseURL        string
}

// NewFalWan25Provider builds a FalWan25Provider from environment
// variables, mirroring NewDALLEProvider's direct-env-read convention:
//   - FAL_KEY: fal.ai API key (same env var name fal's own SDKs use).
//   - WAN_VIDEO_MODEL: model endpoint id (default "fal-ai/wan-25-preview/image-to-video").
//   - WAN_VIDEO_RESOLUTION: "480p" | "720p" | "1080p" (default "720p").
//   - WAN_VIDEO_DURATION: "5" | "10" seconds (default "5").
func NewFalWan25Provider() *FalWan25Provider {
	model := os.Getenv("WAN_VIDEO_MODEL")
	if model == "" {
		model = defaultWanModel
	}
	resolution := os.Getenv("WAN_VIDEO_RESOLUTION")
	if resolution == "" {
		resolution = "720p"
	}
	duration := os.Getenv("WAN_VIDEO_DURATION")
	if duration == "" {
		duration = "5"
	}
	return &FalWan25Provider{
		httpClient:     &http.Client{Timeout: 30 * time.Second},
		downloadClient: &http.Client{Timeout: downloadTimeout},
		apiKey:         os.Getenv("FAL_KEY"),
		model:          model,
		resolution:     resolution,
		duration:       duration,
		baseURL:        defaultFalBaseURL,
	}
}

func (p *FalWan25Provider) Name() string {
	return ports.VideoProviderWan25
}

// queueSubmitResponse is fal.ai's response to a queue submission: the job
// is accepted and can be tracked via statusURL/responseURL.
type queueSubmitResponse struct {
	RequestID   string `json:"request_id"`
	StatusURL   string `json:"status_url"`
	ResponseURL string `json:"response_url"`
	CostUSD     *float64
}

// queueStatusResponse is fal.ai's response when polling statusURL.
type queueStatusResponse struct {
	Status string `json:"status"`
}

// wanVideoOutput is Wan 2.5's raw model output, returned directly (not
// wrapped) by GET responseURL once the job is COMPLETED.
type wanVideoOutput struct {
	Video struct {
		URL         string `json:"url"`
		ContentType string `json:"content_type"`
		FileName    string `json:"file_name"`
	} `json:"video"`
}

func (p *FalWan25Provider) GenerateVideo(ctx context.Context, req ports.VideoGenerationRequest) (*ports.GeneratedVideoAsset, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("FAL_KEY is required")
	}
	if req.ImageURL == "" {
		return nil, fmt.Errorf("video generation requires a publicly reachable image URL")
	}

	submitted, err := p.submit(ctx, req)
	if err != nil {
		return nil, err
	}

	if err := p.pollUntilComplete(ctx, submitted.StatusURL); err != nil {
		return nil, err
	}

	output, err := p.fetchResult(ctx, submitted.ResponseURL)
	if err != nil {
		return nil, err
	}
	if output.Video.URL == "" {
		return nil, fmt.Errorf("wan 2.5 returned no video url")
	}

	data, contentType, err := p.download(ctx, output.Video.URL)
	if err != nil {
		return nil, err
	}
	if contentType == "" {
		contentType = output.Video.ContentType
	}

	return &ports.GeneratedVideoAsset{
		Data:        data,
		ContentType: contentType,
		Extension:   extensionFor(contentType, output.Video.FileName),
		CostUSD:     submitted.CostUSD,
	}, nil
}

// submit performs fal.ai's queue submission: POST /{model} with the
// prompt/image_url/resolution/duration payload, returning the request's
// tracking URLs.
func (p *FalWan25Provider) submit(ctx context.Context, req ports.VideoGenerationRequest) (*queueSubmitResponse, error) {
	prompt := req.Prompt
	if prompt == "" {
		prompt = ports.DefaultMotionPrompt
	}

	body := map[string]any{
		"prompt":                  prompt,
		"image_url":               req.ImageURL,
		"resolution":              p.resolution,
		"duration":                p.duration,
		"negative_prompt":         pickNegativePrompt(req.NegativePrompt),
		"enable_prompt_expansion": true,
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal wan 2.5 request: %w", err)
	}

	endpoint := fmt.Sprintf("%s/%s", p.baseURL, p.model)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build wan 2.5 submit request: %w", err)
	}
	p.setHeaders(httpReq)

	var out queueSubmitResponse
	headers, err := p.do(httpReq, &out)
	if err != nil {
		return nil, fmt.Errorf("submit wan 2.5 video job: %w", err)
	}
	out.CostUSD = extractCostUSD(headers)
	if out.StatusURL == "" || out.ResponseURL == "" {
		return nil, fmt.Errorf("wan 2.5 did not return tracking URLs")
	}
	return &out, nil
}

// pollUntilComplete polls statusURL until fal.ai reports the job as
// COMPLETED, bounded by pollAttempts/pollInterval.
func (p *FalWan25Provider) pollUntilComplete(ctx context.Context, statusURL string) error {
	for attempt := 0; attempt < pollAttempts; attempt++ {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, statusURL, nil)
		if err != nil {
			return fmt.Errorf("build wan 2.5 status request: %w", err)
		}
		p.setHeaders(httpReq)

		var status queueStatusResponse
		if _, err := p.do(httpReq, &status); err != nil {
			return fmt.Errorf("poll wan 2.5 status: %w", err)
		}

		switch strings.ToUpper(status.Status) {
		case "COMPLETED":
			return nil
		case "FAILED", "ERROR":
			return fmt.Errorf("wan 2.5 video generation failed (status %s)", status.Status)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}

	return fmt.Errorf("timed out waiting for wan 2.5 video generation to complete")
}

// fetchResult performs the final GET responseURL, returning the raw model
// output once the job is COMPLETED.
func (p *FalWan25Provider) fetchResult(ctx context.Context, responseURL string) (*wanVideoOutput, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, responseURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build wan 2.5 result request: %w", err)
	}
	p.setHeaders(httpReq)

	var out wanVideoOutput
	if _, err := p.do(httpReq, &out); err != nil {
		return nil, fmt.Errorf("fetch wan 2.5 result: %w", err)
	}
	return &out, nil
}

// download fetches the produced video's bytes from its (fal.ai-hosted)
// public URL.
func (p *FalWan25Provider) download(ctx context.Context, videoURL string) ([]byte, string, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, videoURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("build wan 2.5 video download request: %w", err)
	}

	resp, err := p.downloadClient.Do(httpReq)
	if err != nil {
		return nil, "", fmt.Errorf("download wan 2.5 video: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("read wan 2.5 video bytes: %w", err)
	}
	if resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("download wan 2.5 video returned status %d", resp.StatusCode)
	}

	return data, resp.Header.Get("Content-Type"), nil
}

func (p *FalWan25Provider) setHeaders(req *http.Request) {
	req.Header.Set("Authorization", "Key "+p.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
}

func (p *FalWan25Provider) do(req *http.Request, out interface{}) (http.Header, error) {
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call fal.ai: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read fal.ai response: %w", err)
	}

	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("fal.ai returned status %d: %s", resp.StatusCode, string(body))
	}

	if err := json.Unmarshal(body, out); err != nil {
		return nil, fmt.Errorf("decode fal.ai response: %w", err)
	}
	return resp.Header, nil
}

func pickNegativePrompt(negativePrompt string) string {
	trimmed := strings.TrimSpace(negativePrompt)
	if trimmed == "" {
		return defaultNegativePrompt
	}
	return trimmed
}

func extractCostUSD(headers http.Header) *float64 {
	candidates := []string{
		"x-fal-request-cost",
		"x-request-cost",
		"x-openai-cost",
		"openai-cost-usd",
	}
	for _, key := range candidates {
		raw := strings.TrimSpace(headers.Get(key))
		if raw == "" {
			continue
		}
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil || value < 0 {
			continue
		}
		return &value
	}
	return nil
}

// extensionFor derives a file extension for the downloaded video, preferring
// the response Content-Type and falling back to the fal.ai-provided file
// name, then finally to ".mp4" (Wan 2.5's only documented output format).
func extensionFor(contentType, fileName string) string {
	switch strings.ToLower(strings.TrimSpace(contentType)) {
	case "video/mp4":
		return ".mp4"
	case "video/webm":
		return ".webm"
	case "video/quicktime":
		return ".mov"
	}

	if idx := strings.LastIndex(fileName, "."); idx != -1 {
		return fileName[idx:]
	}

	return ".mp4"
}
