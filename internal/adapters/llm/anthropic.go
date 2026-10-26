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

const anthropicURL = "https://api.anthropic.com/v1/messages"

type AnthropicProvider struct {
	httpClient *http.Client
	apiKey     string
	model      string
}

func NewAnthropicProvider() *AnthropicProvider {
	model := os.Getenv("ANTHROPIC_MODEL")
	if model == "" {
		model = "claude-opus-4-5"
	}
	return &AnthropicProvider{
		httpClient: &http.Client{},
		apiKey:     os.Getenv("ANTHROPIC_API_KEY"),
		model:      model,
	}
}

func (p *AnthropicProvider) GeneratePostIdeas(ctx context.Context, req ports.PostIdeasRequest) (*ports.PostIdeasResponse, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("ANTHROPIC_API_KEY is required")
	}

	body := map[string]any{
		"model":      p.model,
		"max_tokens": 3000,
		"system":     req.ClientSystemPrompt,
		"messages": []map[string]string{
			{"role": "user", "content": buildUserPrompt(req)},
		},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal anthropic request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, anthropicURL, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build anthropic request: %w", err)
	}
	httpReq.Header.Set("x-api-key", p.apiKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")
	httpReq.Header.Set("content-type", "application/json")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("call anthropic: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read anthropic response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("anthropic returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var completion struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return nil, fmt.Errorf("decode anthropic completion: %w", err)
	}
	for _, item := range completion.Content {
		if item.Type == "text" {
			return parsePostIdeasResponse(item.Text)
		}
	}

	return nil, fmt.Errorf("anthropic returned no text content")
}

func (p *AnthropicProvider) ModifyPostIdea(ctx context.Context, systemPrompt, originalText, userInstructions string) (*ports.PostVariation, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("ANTHROPIC_API_KEY is required")
	}

	body := map[string]any{
		"model":      p.model,
		"max_tokens": 800,
		"system":     systemPrompt,
		"messages": []map[string]string{
			{"role": "user", "content": buildModifyUserPrompt(originalText, userInstructions)},
		},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal anthropic request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, anthropicURL, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build anthropic request: %w", err)
	}
	httpReq.Header.Set("x-api-key", p.apiKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")
	httpReq.Header.Set("content-type", "application/json")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("call anthropic: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read anthropic response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("anthropic returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var completion struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return nil, fmt.Errorf("decode anthropic completion: %w", err)
	}
	for _, item := range completion.Content {
		if item.Type == "text" {
			return parsePostVariationResponse(item.Text)
		}
	}

	return nil, fmt.Errorf("anthropic returned no text content")
}

func (p *AnthropicProvider) GenerateMotionPrompt(ctx context.Context, imagePrompt string, postContext string, imageURL string) (string, string, error) {
	if p.apiKey == "" {
		return "", "", fmt.Errorf("ANTHROPIC_API_KEY is required")
	}

	body := map[string]any{
		"model":      p.model,
		"max_tokens": 800,
		"system":     ports.MotionPromptSystemPrompt,
		"messages": []map[string]string{
			{"role": "user", "content": buildMotionUserPrompt(imagePrompt, postContext)},
		},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", "", fmt.Errorf("marshal anthropic request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, anthropicURL, bytes.NewReader(payload))
	if err != nil {
		return "", "", fmt.Errorf("build anthropic request: %w", err)
	}
	httpReq.Header.Set("x-api-key", p.apiKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")
	httpReq.Header.Set("content-type", "application/json")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return "", "", fmt.Errorf("call anthropic: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", fmt.Errorf("read anthropic response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("anthropic returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var completion struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return "", "", fmt.Errorf("decode anthropic completion: %w", err)
	}
	for _, item := range completion.Content {
		if item.Type == "text" {
			return parseMotionPromptResponse(item.Text)
		}
	}

	return "", "", fmt.Errorf("anthropic returned no text content")
}

func (p *AnthropicProvider) ExplainModeration(ctx context.Context, req ports.ModerationExplanationRequest) (string, error) {
	if p.apiKey == "" {
		return "", fmt.Errorf("ANTHROPIC_API_KEY is required")
	}

	body := map[string]any{
		"model":      p.model,
		"max_tokens": 600,
		"system":     req.SystemPrompt,
		"messages": []map[string]string{
			{"role": "user", "content": req.UserPrompt},
		},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("marshal anthropic moderation explanation request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, anthropicURL, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("build anthropic moderation explanation request: %w", err)
	}
	httpReq.Header.Set("x-api-key", p.apiKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")
	httpReq.Header.Set("content-type", "application/json")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("call anthropic moderation explanation: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read anthropic moderation explanation response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("anthropic moderation explanation returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var completion struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return "", fmt.Errorf("decode anthropic moderation explanation: %w", err)
	}
	for _, item := range completion.Content {
		if item.Type == "text" && strings.TrimSpace(item.Text) != "" {
			return item.Text, nil
		}
	}

	return "", fmt.Errorf("anthropic moderation explanation returned no text content")
}
