package image

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

const (
	dalleURL     = "https://api.openai.com/v1/images/generations"
	dalleEditURL = "https://api.openai.com/v1/images/edits"
)

// DALLEProvider is the ports.ImageProvider adapter for OpenAI's DALL-E /
// GPT Image generation and editing APIs.
type DALLEProvider struct {
	httpClient *http.Client
	apiKey     string
	model      string
	size       string
	// editModel is used for images/edits calls (EditImage). dall-e-3 (the
	// default GenerateImage model) doesn't support the edits endpoint, so
	// this defaults to gpt-image-1, which OpenAI's docs list as the
	// endpoint's primary supported model alongside dall-e-2.
	editModel string
	// editSize is the size passed to images/edits. It's tracked
	// separately from size because gpt-image-1 doesn't support dall-e-3's
	// "1024x1792" portrait size, so DALLE_IMAGE_SIZE can't always be
	// reused as-is for edits.
	editSize string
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
	editModel := os.Getenv("DALLE_EDIT_MODEL")
	if editModel == "" {
		editModel = "gpt-image-1"
	}
	// editSize defaults to gpt-image-1's portrait option so, like
	// GenerateImage's DALLE_IMAGE_SIZE default, the result can be fed
	// directly into the Wan 2.5 image-to-video adapter without cropping.
	editSize := os.Getenv("DALLE_EDIT_IMAGE_SIZE")
	if editSize == "" {
		editSize = "1024x1536"
	}
	return &DALLEProvider{
		httpClient: &http.Client{},
		apiKey:     os.Getenv("OPENAI_API_KEY"),
		model:      model,
		size:       size,
		editModel:  editModel,
		editSize:   editSize,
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
		CostUSD:     extractCostUSD(resp.Header),
	}, nil
}

// EditImage calls OpenAI's `POST /v1/images/edits` with one or more source
// images plus req.Prompt, either composing a final image out of multiple
// example photos or editing a single photo per the prompt's instructions.
// This endpoint (unlike /images/generations) supports GPT Image models
// (e.g. gpt-image-1) and dall-e-2 — never dall-e-3 — so it always uses
// p.editModel rather than p.model.
func (p *DALLEProvider) EditImage(ctx context.Context, req ports.ImageEditRequest) (*ports.GeneratedImageAsset, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("OPENAI_API_KEY is required")
	}
	if len(req.Images) == 0 {
		return nil, fmt.Errorf("at least one source image is required")
	}
	if len(req.Images) > ports.MaxEditImages {
		return nil, fmt.Errorf("at most %d source images are supported, got %d", ports.MaxEditImages, len(req.Images))
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	if err := writer.WriteField("model", p.editModel); err != nil {
		return nil, fmt.Errorf("write dall-e edit model field: %w", err)
	}
	if err := writer.WriteField("prompt", req.Prompt); err != nil {
		return nil, fmt.Errorf("write dall-e edit prompt field: %w", err)
	}
	if err := writer.WriteField("n", "1"); err != nil {
		return nil, fmt.Errorf("write dall-e edit n field: %w", err)
	}
	if err := writer.WriteField("size", p.editSize); err != nil {
		return nil, fmt.Errorf("write dall-e edit size field: %w", err)
	}

	// The OpenAI edits endpoint accepts either a single "image" field or,
	// for multi-image composition, repeated "image[]" fields.
	imageField := "image"
	if len(req.Images) > 1 {
		imageField = "image[]"
	}
	for i, img := range req.Images {
		filename := img.Filename
		if filename == "" {
			filename = fmt.Sprintf("image-%d.png", i+1)
		}
		contentType := detectImageMIMEType(img.Data, filename)
		part, err := writer.CreatePart(textproto.MIMEHeader{
			"Content-Disposition": {fmt.Sprintf(`form-data; name=%q; filename=%q`, imageField, filename)},
			"Content-Type":        {contentType},
		})
		if err != nil {
			return nil, fmt.Errorf("create dall-e edit image part: %w", err)
		}
		if _, err := part.Write(img.Data); err != nil {
			return nil, fmt.Errorf("write dall-e edit image part: %w", err)
		}
	}

	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("close dall-e edit multipart body: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, dalleEditURL, &body)
	if err != nil {
		return nil, fmt.Errorf("build dall-e edit request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("call dall-e edit: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read dall-e edit response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("dall-e edit returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var completion struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return nil, fmt.Errorf("decode dall-e edit response: %w", err)
	}
	if len(completion.Data) == 0 || completion.Data[0].B64JSON == "" {
		return nil, fmt.Errorf("dall-e edit returned no image data")
	}

	imageBytes, err := base64.StdEncoding.DecodeString(completion.Data[0].B64JSON)
	if err != nil {
		return nil, fmt.Errorf("decode dall-e edit image base64: %w", err)
	}

	return &ports.GeneratedImageAsset{
		Data:        imageBytes,
		ContentType: "image/png",
		Extension:   ".png",
		CostUSD:     extractCostUSD(resp.Header),
	}, nil
}

func detectImageMIMEType(data []byte, filename string) string {
	if ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(filename)), "."); ext != "" {
		if mt := mime.TypeByExtension("." + ext); mt != "" {
			if mt == "image/jpeg" || mt == "image/png" || mt == "image/webp" {
				if len(data) == 0 || http.DetectContentType(data) == mt || http.DetectContentType(data) == "application/octet-stream" || http.DetectContentType(data) == "text/plain; charset=utf-8" {
					return mt
				}
			}
		}
	}

	if len(data) == 0 {
		return "image/png"
	}

	if mt := http.DetectContentType(data); mt != "application/octet-stream" && mt != "text/plain; charset=utf-8" {
		return mt
	}

	if ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(filename)), "."); ext != "" {
		if mt := mime.TypeByExtension("." + ext); mt != "" {
			return mt
		}
	}
	return "image/png"
}

func extractCostUSD(headers http.Header) *float64 {
	candidates := []string{
		"x-openai-cost",
		"openai-cost-usd",
		"x-request-cost",
		"x-usage-cost-usd",
		"x-fal-request-cost",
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
