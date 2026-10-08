package video

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

const (
	defaultXAIBaseURL    = "https://api.x.ai/v1"
	defaultXAIVideoModel = "grok-imagine-video-1.5"
	// xaiMaxDurationSeconds is the longest clip a single xAI Imagine Video
	// request can render; longer requests are clamped to it.
	xaiMaxDurationSeconds = 15
	// staticXAIUnitPriceUSD is the per-second price used to estimate cost
	// (xAI's responses don't carry one); override it with
	// XAI_VIDEO_UNIT_PRICE_USD.
	staticXAIUnitPriceUSD = 0.05
)

// XAIVideoProvider implements ports.VideoProvider against xAI's official
// Imagine Video REST API (POST /v1/videos/generations, then polling
// GET /v1/videos/{request_id}); it deliberately does NOT go through
// fal.ai's xAI wrapper.
type XAIVideoProvider struct {
	httpClient     *http.Client
	downloadClient *http.Client
	apiKey         string
	model          string
	duration       string
	baseURL        string
	pollInterval   time.Duration
	pollAttempts   int
}

// NewXAIVideoProvider reads XAI_API_KEY, XAI_VIDEO_MODEL (default
// "grok-imagine-video-1.5") and WAN_VIDEO_DURATION (shared default
// duration) from the environment.
func NewXAIVideoProvider() *XAIVideoProvider {
	model := os.Getenv("XAI_VIDEO_MODEL")
	if model == "" {
		model = defaultXAIVideoModel
	}
	duration := os.Getenv("WAN_VIDEO_DURATION")
	if duration == "" {
		duration = "5"
	}
	return &XAIVideoProvider{
		httpClient:     &http.Client{Timeout: 30 * time.Second},
		downloadClient: &http.Client{Timeout: downloadTimeout},
		apiKey:         os.Getenv("XAI_API_KEY"),
		model:          model,
		duration:       duration,
		baseURL:        defaultXAIBaseURL,
		pollInterval:   pollInterval,
		pollAttempts:   pollAttempts,
	}
}

func (p *XAIVideoProvider) Name() string {
	return ports.VideoProviderXAI
}

type xaiSubmitResponse struct {
	RequestID string `json:"request_id"`
}

type xaiStatusResponse struct {
	Status string `json:"status"`
	Video  struct {
		URL      string  `json:"url"`
		Duration float64 `json:"duration"`
	} `json:"video"`
	Error json.RawMessage `json:"error"`
}

func (p *XAIVideoProvider) GenerateVideo(ctx context.Context, req ports.VideoGenerationRequest) (*ports.GeneratedVideoAsset, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("XAI_API_KEY is required")
	}
	if strings.TrimSpace(req.ImageURL) == "" {
		return nil, fmt.Errorf("xai video generation requires an image url")
	}

	seconds := req.DurationSeconds
	if seconds <= 0 {
		parsed, err := strconv.Atoi(strings.TrimSpace(p.duration))
		if err != nil || parsed <= 0 {
			parsed = 5
		}
		seconds = parsed
	}
	if seconds > xaiMaxDurationSeconds {
		seconds = xaiMaxDurationSeconds
	}

	prompt := req.Prompt
	if neg := strings.TrimSpace(req.NegativePrompt); neg != "" {
		prompt = strings.TrimSpace(prompt + ". Avoid: " + neg)
	}

	payload, err := json.Marshal(map[string]any{
		"model":    p.model,
		"prompt":   prompt,
		"image":    map[string]string{"url": req.ImageURL},
		"duration": seconds,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal xai video request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/videos/generations", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build xai video request: %w", err)
	}
	var submitted xaiSubmitResponse
	if err := p.do(httpReq, &submitted); err != nil {
		return nil, fmt.Errorf("submit xai video: %w", err)
	}
	if submitted.RequestID == "" {
		return nil, fmt.Errorf("xai video submit returned no request_id")
	}
	log.Printf("xai: submitted video job request_id=%s duration=%ds", submitted.RequestID, seconds)

	result, err := p.poll(ctx, submitted.RequestID)
	if err != nil {
		return nil, err
	}

	data, contentType, err := p.download(ctx, result.Video.URL)
	if err != nil {
		return nil, err
	}
	if contentType == "" || !strings.HasPrefix(contentType, "video/") {
		contentType = "video/mp4"
	}

	billed := float64(seconds)
	if result.Video.Duration > 0 {
		billed = result.Video.Duration
	}
	cost := calculateXAIVideoCostUSD(billed)

	return &ports.GeneratedVideoAsset{
		Data:        data,
		ContentType: contentType,
		Extension:   extensionFor(contentType, result.Video.URL),
		CostUSD:     &cost,
	}, nil
}

func (p *XAIVideoProvider) poll(ctx context.Context, requestID string) (*xaiStatusResponse, error) {
	statusURL := p.baseURL + "/videos/" + url.PathEscape(requestID)
	for attempt := 0; attempt < p.pollAttempts; attempt++ {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, statusURL, nil)
		if err != nil {
			return nil, fmt.Errorf("build xai status request: %w", err)
		}
		var status xaiStatusResponse
		if err := p.do(httpReq, &status); err != nil {
			return nil, fmt.Errorf("poll xai video status: %w", err)
		}

		switch strings.ToLower(status.Status) {
		case "done", "completed", "succeeded":
			if status.Video.URL == "" {
				return nil, fmt.Errorf("xai video completed without a video url")
			}
			return &status, nil
		case "failed", "expired", "error":
			return nil, fmt.Errorf("xai video generation failed (status %s): %s", status.Status, string(status.Error))
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(p.pollInterval):
		}
	}
	return nil, fmt.Errorf("timed out waiting for xai video generation to complete")
}

func (p *XAIVideoProvider) download(ctx context.Context, videoURL string) ([]byte, string, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, videoURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("build xai video download request: %w", err)
	}
	resp, err := p.downloadClient.Do(httpReq)
	if err != nil {
		return nil, "", fmt.Errorf("download xai video: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("read xai video bytes: %w", err)
	}
	if resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("download xai video returned status %d", resp.StatusCode)
	}
	return data, resp.Header.Get("Content-Type"), nil
}

func (p *XAIVideoProvider) do(req *http.Request, out any) error {
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("call xai: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read xai response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("xai returned status %d: %s", resp.StatusCode, string(body))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode xai response: %w", err)
	}
	return nil
}

// calculateXAIVideoCostUSD estimates the cost of a clip as
// per-second unit price * billed seconds. The unit price comes from
// XAI_VIDEO_UNIT_PRICE_USD when set to a positive float, otherwise
// staticXAIUnitPriceUSD.
func calculateXAIVideoCostUSD(seconds float64) float64 {
	unit := staticXAIUnitPriceUSD
	if raw := strings.TrimSpace(os.Getenv("XAI_VIDEO_UNIT_PRICE_USD")); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil && v > 0 {
			unit = v
		}
	}
	return unit * seconds
}
