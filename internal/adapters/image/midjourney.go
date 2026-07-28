package image

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// MidjourneyProvider is the ports.ImageProvider adapter for Midjourney.
// Midjourney has no official public HTTP API of its own (image generation
// normally happens through Discord), so this adapter talks to a
// configurable third-party relay/proxy service that exposes a simple
// submit-a-job + poll-for-completion HTTP contract (this is how most
// production integrations, e.g. GoAPI/PiAPI/useapi.net-style relays,
// front Midjourney). The base URL and key are fully configurable via env
// vars so any compatible relay can be plugged in without code changes.
type MidjourneyProvider struct {
	httpClient   *http.Client
	baseURL      string
	apiKey       string
	pollInterval time.Duration
	pollTimeout  time.Duration
}

func NewMidjourneyProvider() *MidjourneyProvider {
	return &MidjourneyProvider{
		httpClient:   &http.Client{},
		baseURL:      os.Getenv("MIDJOURNEY_API_BASE_URL"),
		apiKey:       os.Getenv("MIDJOURNEY_API_KEY"),
		pollInterval: envSeconds("MIDJOURNEY_POLL_INTERVAL_SECONDS", 3),
		pollTimeout:  envSeconds("MIDJOURNEY_POLL_TIMEOUT_SECONDS", 120),
	}
}

func (p *MidjourneyProvider) Name() string {
	return ports.ImageProviderMidjourney
}

func (p *MidjourneyProvider) GenerateImage(ctx context.Context, req ports.ImageGenerationRequest) (*ports.GeneratedImageAsset, error) {
	if p.apiKey == "" || p.baseURL == "" {
		return nil, fmt.Errorf("MIDJOURNEY_API_KEY and MIDJOURNEY_API_BASE_URL are required")
	}

	taskID, err := p.submitJob(ctx, req.Prompt)
	if err != nil {
		return nil, fmt.Errorf("submit midjourney job: %w", err)
	}

	imageURL, err := p.pollJob(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("poll midjourney job: %w", err)
	}

	return p.download(ctx, imageURL)
}

func (p *MidjourneyProvider) submitJob(ctx context.Context, prompt string) (string, error) {
	payload, err := json.Marshal(map[string]any{"prompt": prompt})
	if err != nil {
		return "", fmt.Errorf("marshal submit payload: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/imagine", bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("build submit request: %w", err)
	}
	p.setAuthHeaders(httpReq)

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("call submit: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read submit response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("submit returned status %d: %s", resp.StatusCode, string(body))
	}

	var dto struct {
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal(body, &dto); err != nil {
		return "", fmt.Errorf("decode submit response: %w", err)
	}
	if dto.TaskID == "" {
		return "", fmt.Errorf("submit response missing task_id")
	}

	return dto.TaskID, nil
}

func (p *MidjourneyProvider) pollJob(ctx context.Context, taskID string) (string, error) {
	deadline := time.Now().Add(p.pollTimeout)

	for {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+"/tasks/"+taskID, nil)
		if err != nil {
			return "", fmt.Errorf("build poll request: %w", err)
		}
		p.setAuthHeaders(httpReq)

		resp, err := p.httpClient.Do(httpReq)
		if err != nil {
			return "", fmt.Errorf("call poll: %w", err)
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return "", fmt.Errorf("read poll response: %w", readErr)
		}
		if resp.StatusCode >= 300 {
			return "", fmt.Errorf("poll returned status %d: %s", resp.StatusCode, string(body))
		}

		var dto struct {
			Status   string `json:"status"`
			ImageURL string `json:"image_url"`
			Error    string `json:"error"`
		}
		if err := json.Unmarshal(body, &dto); err != nil {
			return "", fmt.Errorf("decode poll response: %w", err)
		}

		switch dto.Status {
		case "completed", "finished", "success":
			if dto.ImageURL == "" {
				return "", fmt.Errorf("poll response missing image_url")
			}
			return dto.ImageURL, nil
		case "failed", "error":
			return "", fmt.Errorf("midjourney job failed: %s", dto.Error)
		}

		if time.Now().After(deadline) {
			return "", fmt.Errorf("timed out waiting for midjourney job %q", taskID)
		}

		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(p.pollInterval):
		}
	}
}

func (p *MidjourneyProvider) download(ctx context.Context, imageURL string) (*ports.GeneratedImageAsset, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build download request: %w", err)
	}

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("download image: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read downloaded image: %w", err)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("download returned status %d", resp.StatusCode)
	}

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "image/png"
	}

	return &ports.GeneratedImageAsset{
		Data:        data,
		ContentType: contentType,
		Extension:   extensionForContentType(contentType),
	}, nil
}

func (p *MidjourneyProvider) setAuthHeaders(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("Content-Type", "application/json")
}

func extensionForContentType(contentType string) string {
	switch contentType {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	default:
		return ".png"
	}
}

func envSeconds(key string, fallback int) time.Duration {
	if raw := os.Getenv(key); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			return time.Duration(parsed) * time.Second
		}
	}
	return time.Duration(fallback) * time.Second
}
