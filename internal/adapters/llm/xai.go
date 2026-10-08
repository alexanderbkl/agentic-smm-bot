package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

const xaiURL = "https://api.x.ai/v1/chat/completions"

type XAIProvider struct {
	httpClient *http.Client
	apiKey     string
	model      string
}

func NewXAIProvider() *XAIProvider {
	model := os.Getenv("XAI_MODEL")
	if model == "" {
		model = "grok-3"
	}
	return &XAIProvider{
		httpClient: &http.Client{},
		apiKey:     os.Getenv("XAI_API_KEY"),
		model:      model,
	}
}

func (p *XAIProvider) GeneratePostIdeas(ctx context.Context, req ports.PostIdeasRequest) (*ports.PostIdeasResponse, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("XAI_API_KEY is required")
	}

	body := map[string]any{
		"model": p.model,
		"messages": []map[string]string{
			{"role": "system", "content": req.ClientSystemPrompt},
			{"role": "user", "content": buildUserPrompt(req)},
		},
		"response_format": map[string]string{"type": "json_object"},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal xai request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, xaiURL, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build xai request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("call xai: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read xai response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("xai returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return nil, fmt.Errorf("decode xai completion: %w", err)
	}
	if len(completion.Choices) == 0 {
		return nil, fmt.Errorf("xai returned no choices")
	}

	return parsePostIdeasResponse(completion.Choices[0].Message.Content)
}

func (p *XAIProvider) ModifyPostIdea(ctx context.Context, systemPrompt, originalText, userInstructions string) (*ports.PostVariation, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("XAI_API_KEY is required")
	}

	body := map[string]any{
		"model": p.model,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": buildModifyUserPrompt(originalText, userInstructions)},
		},
		"response_format": map[string]string{"type": "json_object"},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal xai request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, xaiURL, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build xai request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("call xai: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read xai response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("xai returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return nil, fmt.Errorf("decode xai completion: %w", err)
	}
	if len(completion.Choices) == 0 {
		return nil, fmt.Errorf("xai returned no choices")
	}

	return parsePostVariationResponse(completion.Choices[0].Message.Content)
}

func (p *XAIProvider) GenerateMotionPrompt(ctx context.Context, imagePrompt string, postContext string, imageURL string) (string, string, error) {
	if p.apiKey == "" {
		return "", "", fmt.Errorf("XAI_API_KEY is required")
	}

	body := map[string]any{
		"model": p.model,
		"messages": []map[string]string{
			{"role": "system", "content": ports.MotionPromptSystemPrompt},
			{"role": "user", "content": buildMotionUserPrompt(imagePrompt, postContext)},
		},
		"response_format": map[string]string{"type": "json_object"},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", "", fmt.Errorf("marshal xai request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, xaiURL, bytes.NewReader(payload))
	if err != nil {
		return "", "", fmt.Errorf("build xai request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return "", "", fmt.Errorf("call xai: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", fmt.Errorf("read xai response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("xai returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return "", "", fmt.Errorf("decode xai completion: %w", err)
	}
	if len(completion.Choices) == 0 {
		return "", "", fmt.Errorf("xai returned no choices")
	}

	return parseMotionPromptResponse(completion.Choices[0].Message.Content)
}

func (p *XAIProvider) ExplainModeration(ctx context.Context, req ports.ModerationExplanationRequest) (string, error) {
	if p.apiKey == "" {
		return "", fmt.Errorf("XAI_API_KEY is required")
	}

	body := map[string]any{
		"model": p.model,
		"messages": []map[string]string{
			{"role": "system", "content": req.SystemPrompt},
			{"role": "user", "content": req.UserPrompt},
		},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("marshal xai moderation explanation request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, xaiURL, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("build xai moderation explanation request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("call xai moderation explanation: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read xai moderation explanation response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("xai moderation explanation returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return "", fmt.Errorf("decode xai moderation explanation response: %w", err)
	}
	if len(completion.Choices) == 0 {
		return "", fmt.Errorf("xai moderation explanation returned no choices")
	}
	text := strings.TrimSpace(completion.Choices[0].Message.Content)
	if text == "" {
		return "", fmt.Errorf("xai moderation explanation returned empty text")
	}
	return text, nil
}
