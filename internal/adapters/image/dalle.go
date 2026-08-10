package image

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

const dalleURL = "https://api.openai.com/v1/images/generations"

// DALLEProvider is the ports.ImageProvider adapter for OpenAI's DALL-E
// image generation API.
type DALLEProvider struct {
	httpClient *http.Client
	apiKey     string
	model      string
	size       string
}

func NewDALLEProvider() *DALLEProvider {
	model := os.Getenv("DALLE_MODEL")
	if model == "" {
		model = "dall-e-3"
	}
	// DALLE_IMAGE_SIZE defaults to the original square "1024x1024" to keep
	// existing behavior/cost unchanged. Set it to the portrait
	// "1024x1792" if you plan to feed generated images into the Wan 2.5
	// image-to-video adapter (internal/adapters/video): Wan 2.5's
	// image-to-video endpoint has no aspect_ratio input, it simply
	// inherits the source image's own aspect ratio, so a 9:16 Reel/Short
	// requires a portrait base image.
	size := os.Getenv("DALLE_IMAGE_SIZE")
	if size == "" {
		size = "1024x1024"
	}
	return &DALLEProvider{
		httpClient: &http.Client{},
		apiKey:     os.Getenv("OPENAI_API_KEY"),
		model:      model,
		size:       size,
	}
}

func (p *DALLEProvider) Name() string {
	return ports.ImageProviderDALLE
}

func (p *DALLEProvider) GenerateImage(ctx context.Context, req ports.ImageGenerationRequest) (*ports.GeneratedImageAsset, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("OPENAI_API_KEY is required")
	}

	body := map[string]any{
		"model":  p.model,
		"prompt": req.Prompt,
		"n":      1,
		"size":   p.size,
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal dall-e request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, dalleURL, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build dall-e request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("call dall-e: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read dall-e response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("dall-e returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var completion struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return nil, fmt.Errorf("decode dall-e response: %w", err)
	}
	if len(completion.Data) == 0 || completion.Data[0].B64JSON == "" {
		return nil, fmt.Errorf("dall-e returned no image data")
	}

	imageBytes, err := base64.StdEncoding.DecodeString(completion.Data[0].B64JSON)
	if err != nil {
		return nil, fmt.Errorf("decode dall-e image base64: %w", err)
	}

	return &ports.GeneratedImageAsset{
		Data:        imageBytes,
		ContentType: "image/png",
		Extension:   ".png",
	}, nil
}
