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
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

const (
	geminiImageURLFormat = "https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent"
	// defaultGeminiImageModel is Google's "Nano Banana 2" model id.
	defaultGeminiImageModel = "gemini-3.1-flash-image-preview"
	// geminiImageCostUSD is the published price of one 1K-resolution image
	// (~1,120 output tokens at $60/1M).
	geminiImageCostUSD = 0.067
)

// GeminiProvider is the ports.ImageProvider adapter for Gemini's native
// image generation ("Nano Banana"), covering both text-to-image and
// image-conditioned editing/composition via generateContent.
type GeminiProvider struct {
	httpClient *http.Client
	apiKey     string
	model      string
	baseURL    string
}

func NewGeminiProvider() *GeminiProvider {
	model := strings.TrimSpace(os.Getenv("GEMINI_IMAGE_MODEL"))
	if model == "" {
		model = defaultGeminiImageModel
	}
	return &GeminiProvider{
		httpClient: &http.Client{},
		apiKey:     os.Getenv("GEMINI_API_KEY"),
		model:      model,
		baseURL:    geminiImageURLFormat,
	}
}

func (p *GeminiProvider) Name() string { return ports.ImageProviderGemini }

func (p *GeminiProvider) GenerateImage(ctx context.Context, req ports.ImageGenerationRequest) (*ports.GeneratedImageAsset, error) {
	return p.generate(ctx, req.Prompt, nil)
}

func (p *GeminiProvider) EditImage(ctx context.Context, req ports.ImageEditRequest) (*ports.GeneratedImageAsset, error) {
	if len(req.Images) == 0 {
		return nil, fmt.Errorf("at least one source image is required")
	}
	if len(req.Images) > ports.MaxEditImages {
		return nil, fmt.Errorf("at most %d source images are supported, got %d", ports.MaxEditImages, len(req.Images))
	}
	return p.generate(ctx, req.Prompt, req.Images)
}

func (p *GeminiProvider) generate(ctx context.Context, prompt string, images []ports.ImageInput) (*ports.GeneratedImageAsset, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("GEMINI_API_KEY is required")
	}

	parts := []map[string]any{{"text": prompt}}
	for i, img := range images {
		filename := img.Filename
		if filename == "" {
			filename = fmt.Sprintf("image-%d.png", i+1)
		}
		parts = append(parts, map[string]any{"inline_data": map[string]any{
			"mime_type": detectImageMIMEType(img.Data, filename),
			"data":      base64.StdEncoding.EncodeToString(img.Data),
		}})
	}
	payload, err := json.Marshal(map[string]any{
		"contents":         []map[string]any{{"parts": parts}},
		"generationConfig": map[string]any{"responseModalities": []string{"IMAGE"}, "imageConfig": map[string]any{"aspectRatio": "2:3"}},
	})
	if err != nil {
		return nil, fmt.Errorf("marshal gemini image request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf(p.baseURL, p.model), bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build gemini image request: %w", err)
	}
	httpReq.Header.Set("x-goog-api-key", p.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("call gemini image: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read gemini image response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("gemini image returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var out struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					InlineData *struct {
						MimeType string `json:"mimeType"`
						Data     string `json:"data"`
					} `json:"inlineData"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, fmt.Errorf("decode gemini image response: %w", err)
	}
	for _, c := range out.Candidates {
		for _, part := range c.Content.Parts {
			if part.InlineData == nil || part.InlineData.Data == "" {
				continue
			}
			data, err := base64.StdEncoding.DecodeString(part.InlineData.Data)
			if err != nil {
				return nil, fmt.Errorf("decode gemini image base64: %w", err)
			}
			contentType, ext := part.InlineData.MimeType, ".png"
			switch contentType {
			case "image/jpeg":
				ext = ".jpg"
			case "image/webp":
				ext = ".webp"
			case "image/png":
			default:
				contentType = "image/png"
			}
			cost := geminiImageCostUSD
			return &ports.GeneratedImageAsset{Data: data, ContentType: contentType, Extension: ext, CostUSD: &cost}, nil
		}
	}
	return nil, fmt.Errorf("gemini image returned no image data")
}
