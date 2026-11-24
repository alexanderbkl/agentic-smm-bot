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

const openAIURL = "https://api.openai.com/v1/chat/completions"

type OpenAIProvider struct {
	httpClient *http.Client
	apiKey     string
	model      string
	// baseURL and provider let the same implementation serve any
	// OpenAI-compatible endpoint (refuseless.com resells DeepSeek behind
	// one). Empty values mean OpenAI.
	baseURL  string
	provider string
	keyEnv   string
}

func NewOpenAIProvider() *OpenAIProvider {
	model := os.Getenv("OPENAI_MODEL")
	if model == "" {
		model = "gpt-4o"
	}
	return &OpenAIProvider{
		httpClient: &http.Client{},
		apiKey:     os.Getenv("OPENAI_API_KEY"),
		model:      model,
		baseURL:    openAIURL,
		provider:   "openai",
		keyEnv:     "OPENAI_API_KEY",
	}
}

// url returns the chat-completions endpoint, defaulting to OpenAI when the
// field is unset (zero-value providers in tests).
func (p *OpenAIProvider) url() string {
	if p.baseURL == "" {
		return openAIURL
	}
	return p.baseURL
}

// label names the provider in usage events and log lines.
func (p *OpenAIProvider) label() string {
	if p.provider == "" {
		return "openai"
	}
	return p.provider
}

// missingKeyError names the env var this provider needs, so a misconfigured
// refuseless key is not reported as an OpenAI problem.
func (p *OpenAIProvider) missingKeyError() error {
	name := p.keyEnv
	if name == "" {
		name = "OPENAI_API_KEY"
	}
	return fmt.Errorf("%s is required", name)
}

func (p *OpenAIProvider) GeneratePostIdeas(ctx context.Context, req ports.PostIdeasRequest) (*ports.PostIdeasResponse, error) {
	if p.apiKey == "" {
		return nil, p.missingKeyError()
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
		return nil, fmt.Errorf("marshal openai request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url(), bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build openai request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("call openai: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read openai response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("openai returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return nil, fmt.Errorf("decode openai completion: %w", err)
	}
	if len(completion.Choices) == 0 {
		return nil, fmt.Errorf("openai returned no choices")
	}

	ideas, err := parsePostIdeasResponse(completion.Choices[0].Message.Content)
	if err != nil {
		return nil, err
	}
	ideas.CostUSD = estimateTextCostUSD(p.model, completion.Usage.PromptTokens, completion.Usage.CompletionTokens)
	return ideas, nil
}

func (p *OpenAIProvider) ModifyPostIdea(ctx context.Context, systemPrompt, originalText, userInstructions string) (*ports.PostVariation, error) {
	if p.apiKey == "" {
		return nil, p.missingKeyError()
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
		return nil, fmt.Errorf("marshal openai request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url(), bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build openai request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("call openai: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read openai response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("openai returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return nil, fmt.Errorf("decode openai completion: %w", err)
	}
	if len(completion.Choices) == 0 {
		return nil, fmt.Errorf("openai returned no choices")
	}

	variation, err := parsePostVariationResponse(completion.Choices[0].Message.Content)
	if err != nil {
		return nil, err
	}
	variation.CostUSD = estimateTextCostUSD(p.model, completion.Usage.PromptTokens, completion.Usage.CompletionTokens)
	return variation, nil
}

// motionPromptModel is the vision-capable model GenerateMotionPrompt always
// uses so it can analyze the source image, regardless of OPENAI_MODEL.
const motionPromptModel = "gpt-4o"

func (p *OpenAIProvider) GenerateMotionPrompt(ctx context.Context, imagePrompt string, postContext string, imageURL string) (string, string, error) {
	if p.apiKey == "" {
		return "", "", p.missingKeyError()
	}

	userContent := []map[string]any{
		{"type": "text", "text": buildMotionUserPrompt(imagePrompt, postContext)},
	}
	if strings.TrimSpace(imageURL) != "" {
		userContent = append(userContent, map[string]any{
			"type":      "image_url",
			"image_url": map[string]string{"url": imageURL},
		})
	}

	body := map[string]any{
		"model": motionPromptModel,
		"messages": []map[string]any{
			{"role": "system", "content": ports.MotionPromptSystemPrompt},
			{"role": "user", "content": userContent},
		},
		"response_format": map[string]string{"type": "json_object"},
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return "", "", fmt.Errorf("marshal openai request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url(), bytes.NewReader(payload))
	if err != nil {
		return "", "", fmt.Errorf("build openai request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return "", "", fmt.Errorf("call openai: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", fmt.Errorf("read openai response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("openai returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return "", "", fmt.Errorf("decode openai completion: %w", err)
	}
	if len(completion.Choices) == 0 {
		return "", "", fmt.Errorf("openai returned no choices")
	}

	return parseMotionPromptResponse(completion.Choices[0].Message.Content)
}

func (p *OpenAIProvider) ExplainModeration(ctx context.Context, req ports.ModerationExplanationRequest) (string, error) {
	if p.apiKey == "" {
		return "", p.missingKeyError()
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
		return "", fmt.Errorf("marshal openai moderation explanation request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url(), bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("build openai moderation explanation request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("call openai moderation explanation: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read openai moderation explanation response: %w", err)
	}
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("openai moderation explanation returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return "", fmt.Errorf("decode openai moderation explanation response: %w", err)
	}
	if len(completion.Choices) == 0 {
		return "", fmt.Errorf("openai moderation explanation returned no choices")
	}
	return completion.Choices[0].Message.Content, nil
}
