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
	// xaiMaxChunkSeconds is the longest clip a single xAI Imagine Video
	// request can render; longer videos (up to
	// ports.MaxVideoDurationSeconds) are split into chunks of at most this
	// length and stitched together. Set to 0 to disable chunking.
	xaiMaxChunkSeconds = 15
	// staticXAIUnitPriceUSD is the per-second price used to estimate cost
	// (xAI's responses don't carry one); override it with
	// XAI_VIDEO_UNIT_PRICE_USD.
	staticXAIUnitPriceUSD = 0.14
	// xaiInputImageFeeUSD is the flat fee xAI charges per input image
	// (one per generated chunk).
	xaiInputImageFeeUSD = 0.01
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
	// objectStorage publishes intermediate chunk last-frames so they can
	// seed the next chunk (only needed for videos > xaiMaxChunkSeconds).
	objectStorage ports.ObjectStorage
}

// NewXAIVideoProvider reads XAI_API_KEY, XAI_VIDEO_MODEL (default
// "grok-imagine-video-1.5") and WAN_VIDEO_DURATION (shared default
// duration) from the environment.
func NewXAIVideoProvider(objectStorage ports.ObjectStorage) *XAIVideoProvider {
	model := os.Getenv("XAI_VIDEO_MODEL")
	if model == "" {
		model = defaultXAIVideoModel
	} else if !strings.HasPrefix(strings.ToLower(model), "grok") {
		log.Printf("xai: ignoring XAI_VIDEO_MODEL=%q (not a grok model); using %s", model, defaultXAIVideoModel)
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
		objectStorage:  objectStorage,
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

	chunks := splitByMaxChunk(normalizeDuration(req.DurationSeconds, p.duration), xaiMaxChunkSeconds)
	log.Printf("xai: starting video generation (model=%s requested=%ds chunks=%v)", p.model, req.DurationSeconds, chunks)

	var billed float64
	data, contentType, fileName, err := generateChunked(ctx, "xai", p.objectStorage, req.ImageURL, chunks,
		func(ctx context.Context, imageURL string, seconds int) ([]byte, string, string, error) {
			d, ct, fn, secs, err := p.generateChunk(ctx, req, imageURL, seconds)
			billed += secs
			return d, ct, fn, err
		})
	if err != nil {
		return nil, err
	}

	cost := calculateXAIVideoCostUSD(billed) + xaiInputImageFeeUSD*float64(len(chunks))
	return &ports.GeneratedVideoAsset{
		Data:        data,
		ContentType: contentType,
		Extension:   extensionFor(contentType, fileName),
		CostUSD:     &cost,
	}, nil
}

// generateChunk performs one submit/poll/download round trip for a clip of
// at most xaiMaxChunkSeconds, returning the billed seconds.
func (p *XAIVideoProvider) generateChunk(ctx context.Context, req ports.VideoGenerationRequest, imageURL string, seconds int) ([]byte, string, string, float64, error) {
	prompt := req.Prompt
	if neg := strings.TrimSpace(req.NegativePrompt); neg != "" {
		prompt = strings.TrimSpace(prompt + ". Avoid: " + neg)
	}

	payload, err := json.Marshal(map[string]any{
		"model":    p.model,
		"prompt":   prompt,
		"image":    map[string]string{"url": imageURL},
		"duration": seconds,
	})
	if err != nil {
		return nil, "", "", 0, fmt.Errorf("marshal xai video request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/videos/generations", bytes.NewReader(payload))
	if err != nil {
		return nil, "", "", 0, fmt.Errorf("build xai video request: %w", err)
	}
	var submitted xaiSubmitResponse
	if err := p.do(httpReq, &submitted); err != nil {
		return nil, "", "", 0, fmt.Errorf("submit xai video: %w", err)
	}
	if submitted.RequestID == "" {
		return nil, "", "", 0, fmt.Errorf("xai video submit returned no request_id")
	}
	log.Printf("xai: submitted video job request_id=%s duration=%ds", submitted.RequestID, seconds)

	result, err := p.poll(ctx, submitted.RequestID)
	if err != nil {
		return nil, "", "", 0, err
	}
	data, contentType, err := p.download(ctx, result.Video.URL)
	if err != nil {
		return nil, "", "", 0, err
	}
	if contentType == "" || !strings.HasPrefix(contentType, "video/") {
		contentType = "video/mp4"
	}
	billed := float64(seconds)
	if result.Video.Duration > 0 {
		billed = result.Video.Duration
	}
	return data, contentType, result.Video.URL, billed, nil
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
