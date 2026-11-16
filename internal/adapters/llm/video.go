package llm

// video.go implements the generic RunVideoTask completion shared by the
// Video Studio (transcript translation, video analysis, short ranking).
// Each provider only differs in how it encodes a text + optional images
// message; the prompts and JSON contracts live in the application layer.

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

func openAIContent(text string, images [][]byte) any {
	if len(images) == 0 {
		return text
	}
	parts := []map[string]any{{"type": "text", "text": text}}
	for _, image := range images {
		dataURI := "data:" + detectImageMIME(image) + ";base64," + base64.StdEncoding.EncodeToString(image)
		parts = append(parts, map[string]any{
			"type":      "image_url",
			"image_url": map[string]string{"url": dataURI},
		})
	}
	return parts
}

func (p *OpenAIProvider) RunVideoTask(ctx context.Context, req ports.VideoTaskRequest) (*ports.VideoTaskResponse, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("OPENAI_API_KEY is required")
	}
	text, cost, err := chatCompletion(ctx, p.httpClient, openAIURL, p.apiKey, p.model, "openai", []map[string]any{
		{"role": "system", "content": req.SystemPrompt},
		{"role": "user", "content": openAIContent(req.UserPrompt, req.Images)},
	}, req.JSONMode)
	if err != nil {
		return nil, err
	}
	return &ports.VideoTaskResponse{Text: text, CostUSD: cost}, nil
}

func (p *XAIProvider) RunVideoTask(ctx context.Context, req ports.VideoTaskRequest) (*ports.VideoTaskResponse, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("XAI_API_KEY is required")
	}
	model := p.model
	if len(req.Images) > 0 {
		model = os.Getenv("XAI_VISION_MODEL")
		if model == "" {
			model = "grok-4"
		}
	}
	text, cost, err := chatCompletion(ctx, p.httpClient, xaiURL, p.apiKey, model, "xai", []map[string]any{
		{"role": "system", "content": req.SystemPrompt},
		{"role": "user", "content": openAIContent(req.UserPrompt, req.Images)},
	}, req.JSONMode)
	if err != nil {
		return nil, err
	}
	return &ports.VideoTaskResponse{Text: text, CostUSD: cost}, nil
}

func (p *GeminiProvider) RunVideoTask(ctx context.Context, req ports.VideoTaskRequest) (*ports.VideoTaskResponse, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("GEMINI_API_KEY is required")
	}
	parts := []map[string]any{{"text": req.UserPrompt}}
	for _, image := range req.Images {
		parts = append(parts, map[string]any{"inline_data": map[string]string{
			"mime_type": detectImageMIME(image),
			"data":      base64.StdEncoding.EncodeToString(image),
		}})
	}
	text, cost, err := p.generate(ctx, req.SystemPrompt, parts, req.JSONMode)
	if err != nil {
		return nil, err
	}
	return &ports.VideoTaskResponse{Text: text, CostUSD: cost}, nil
}

func (p *AnthropicProvider) RunVideoTask(ctx context.Context, req ports.VideoTaskRequest) (*ports.VideoTaskResponse, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("ANTHROPIC_API_KEY is required")
	}
	content := []map[string]any{}
	for _, image := range req.Images {
		content = append(content, map[string]any{
			"type": "image",
			"source": map[string]string{
				"type":       "base64",
				"media_type": detectImageMIME(image),
				"data":       base64.StdEncoding.EncodeToString(image),
			},
		})
	}
	content = append(content, map[string]any{"type": "text", "text": req.UserPrompt})
	text, err := p.message(ctx, req.SystemPrompt, content, 8000)
	if err != nil {
		return nil, err
	}
	return &ports.VideoTaskResponse{Text: text}, nil
}
