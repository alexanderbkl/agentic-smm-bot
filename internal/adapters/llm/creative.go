package llm

// creative.go implements the "Newsjack" (GenerateNewsjackIdeas) and "Roast
// My Draft" (CritiqueDraft) LLMProvider methods for every provider, sharing
// small per-provider request helpers so each method is only prompt wiring.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// maxErrorBodyBytes caps how much of a provider error body is echoed back
// in returned errors.
const maxErrorBodyBytes = 2048

func truncateBody(b []byte) string {
	if len(b) > maxErrorBodyBytes {
		return string(b[:maxErrorBodyBytes]) + "…"
	}
	return string(b)
}

func postJSON(ctx context.Context, client *http.Client, endpoint string, headers map[string]string, body any, provider string) ([]byte, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal %s request: %w", provider, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build %s request: %w", provider, err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call %s: %w", provider, err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read %s response: %w", provider, err)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s returned status %d: %s", provider, resp.StatusCode, truncateBody(respBody))
	}
	return respBody, nil
}

// --- OpenAI-compatible chat completions (OpenAI, xAI) -----------------------

func chatCompletion(ctx context.Context, client *http.Client, endpoint, apiKey, model, provider string, messages []map[string]any, jsonMode bool) (string, *float64, error) {
	body := map[string]any{"model": model, "messages": messages}
	if jsonMode {
		body["response_format"] = map[string]string{"type": "json_object"}
	}
	respBody, err := postJSON(ctx, client, endpoint, map[string]string{"Authorization": "Bearer " + apiKey}, body, provider)
	if err != nil {
		return "", nil, err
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
		return "", nil, fmt.Errorf("decode %s completion: %w", provider, err)
	}
	if len(completion.Choices) == 0 {
		return "", nil, fmt.Errorf("%s returned no choices", provider)
	}
	return completion.Choices[0].Message.Content,
		estimateTextCostUSD(model, completion.Usage.PromptTokens, completion.Usage.CompletionTokens), nil
}

func chatUserContent(text string, image []byte) any {
	if len(image) == 0 {
		return text
	}
	dataURI := "data:" + detectImageMIME(image) + ";base64," + base64.StdEncoding.EncodeToString(image)
	return []map[string]any{
		{"type": "text", "text": text},
		{"type": "image_url", "image_url": map[string]string{"url": dataURI}},
	}
}

func chatNewsjack(ctx context.Context, client *http.Client, endpoint, apiKey, model, provider, systemPrompt, trendInput, language string) (*ports.PostIdeasResponse, error) {
	text, cost, err := chatCompletion(ctx, client, endpoint, apiKey, model, provider, []map[string]any{
		{"role": "system", "content": buildNewsjackSystemPrompt(systemPrompt)},
		{"role": "user", "content": buildNewsjackUserPrompt(trendInput, language)},
	}, true)
	if err != nil {
		return nil, err
	}
	ideas, err := parsePostIdeasResponse(text)
	if err != nil {
		return nil, err
	}
	ideas.CostUSD = cost
	return ideas, nil
}

func chatCritique(ctx context.Context, client *http.Client, endpoint, apiKey, model, provider, clientProfile, draftText string, image []byte, language string) (*ports.DraftCritique, error) {
	text, cost, err := chatCompletion(ctx, client, endpoint, apiKey, model, provider, []map[string]any{
		{"role": "system", "content": buildCritiqueSystemPrompt(clientProfile)},
		{"role": "user", "content": chatUserContent(buildCritiqueUserPrompt(draftText, len(image) > 0, language), image)},
	}, false)
	if err != nil {
		return nil, err
	}
	return newCritique(text, cost, provider)
}

func newCritique(text string, cost *float64, provider string) (*ports.DraftCritique, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("%s returned an empty critique", provider)
	}
	return &ports.DraftCritique{Text: text, CostUSD: cost}, nil
}

func (p *OpenAIProvider) GenerateNewsjackIdeas(ctx context.Context, systemPrompt, trendInput, language string) (*ports.PostIdeasResponse, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("OPENAI_API_KEY is required")
	}
	return chatNewsjack(ctx, p.httpClient, openAIURL, p.apiKey, p.model, "openai", systemPrompt, trendInput, language)
}

func (p *OpenAIProvider) CritiqueDraft(ctx context.Context, clientProfile, draftText string, draftImage []byte, language string) (*ports.DraftCritique, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("OPENAI_API_KEY is required")
	}
	return chatCritique(ctx, p.httpClient, openAIURL, p.apiKey, p.model, "openai", clientProfile, draftText, draftImage, language)
}

func (p *XAIProvider) GenerateNewsjackIdeas(ctx context.Context, systemPrompt, trendInput, language string) (*ports.PostIdeasResponse, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("XAI_API_KEY is required")
	}
	return chatNewsjack(ctx, p.httpClient, xaiURL, p.apiKey, p.model, "xai", systemPrompt, trendInput, language)
}

// CritiqueDraft uses XAI_VISION_MODEL (default "grok-4") when an image is
// attached, since not every Grok text model accepts image input.
func (p *XAIProvider) CritiqueDraft(ctx context.Context, clientProfile, draftText string, draftImage []byte, language string) (*ports.DraftCritique, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("XAI_API_KEY is required")
	}
	model := p.model
	if len(draftImage) > 0 {
		model = os.Getenv("XAI_VISION_MODEL")
		if model == "" {
			model = "grok-4"
		}
	}
	return chatCritique(ctx, p.httpClient, xaiURL, p.apiKey, model, "xai", clientProfile, draftText, draftImage, language)
}

// --- Gemini -----------------------------------------------------------------

func (p *GeminiProvider) generate(ctx context.Context, systemPrompt string, parts []map[string]any, jsonMode bool) (string, *float64, error) {
	endpoint := fmt.Sprintf(
		"https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s",
		url.PathEscape(p.model),
		url.QueryEscape(p.apiKey),
	)
	body := map[string]any{
		"system_instruction": map[string]any{
			"parts": []map[string]string{{"text": systemPrompt}},
		},
		"contents": []map[string]any{{"role": "user", "parts": parts}},
	}
	if jsonMode {
		body["generationConfig"] = map[string]string{"response_mime_type": "application/json"}
	}
	respBody, err := postJSON(ctx, p.httpClient, endpoint, nil, body, "gemini")
	if err != nil {
		// The endpoint embeds the API key; make sure it never leaks via
		// a wrapped *url.Error.
		return "", nil, fmt.Errorf("%s", strings.ReplaceAll(err.Error(), p.apiKey, "***"))
	}
	var completion struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		UsageMetadata struct {
			PromptTokenCount     int `json:"promptTokenCount"`
			CandidatesTokenCount int `json:"candidatesTokenCount"`
			ThoughtsTokenCount   int `json:"thoughtsTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return "", nil, fmt.Errorf("decode gemini completion: %w", err)
	}
	if len(completion.Candidates) == 0 || len(completion.Candidates[0].Content.Parts) == 0 {
		return "", nil, fmt.Errorf("gemini returned no content")
	}
	var text strings.Builder
	for _, part := range completion.Candidates[0].Content.Parts {
		text.WriteString(part.Text)
	}
	usage := completion.UsageMetadata
	return text.String(), estimateTextCostUSD(p.model, usage.PromptTokenCount, usage.CandidatesTokenCount+usage.ThoughtsTokenCount), nil
}

func (p *GeminiProvider) GenerateNewsjackIdeas(ctx context.Context, systemPrompt, trendInput, language string) (*ports.PostIdeasResponse, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("GEMINI_API_KEY is required")
	}
	text, cost, err := p.generate(ctx, buildNewsjackSystemPrompt(systemPrompt), []map[string]any{
		{"text": buildNewsjackUserPrompt(trendInput, language)},
	}, true)
	if err != nil {
		return nil, err
	}
	ideas, err := parsePostIdeasResponse(text)
	if err != nil {
		return nil, err
	}
	ideas.CostUSD = cost
	return ideas, nil
}

// CritiqueDraft sends the image inline (base64) so Gemini's multimodal
// models can analyze the visual alongside the copy.
func (p *GeminiProvider) CritiqueDraft(ctx context.Context, clientProfile, draftText string, draftImage []byte, language string) (*ports.DraftCritique, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("GEMINI_API_KEY is required")
	}
	parts := []map[string]any{{"text": buildCritiqueUserPrompt(draftText, len(draftImage) > 0, language)}}
	if len(draftImage) > 0 {
		parts = append(parts, map[string]any{"inline_data": map[string]string{
			"mime_type": detectImageMIME(draftImage),
			"data":      base64.StdEncoding.EncodeToString(draftImage),
		}})
	}
	text, cost, err := p.generate(ctx, buildCritiqueSystemPrompt(clientProfile), parts, false)
	if err != nil {
		return nil, err
	}
	return newCritique(text, cost, "gemini")
}

// --- Anthropic --------------------------------------------------------------

func (p *AnthropicProvider) message(ctx context.Context, systemPrompt string, content []map[string]any, maxTokens int) (string, error) {
	body := map[string]any{
		"model":      p.model,
		"max_tokens": maxTokens,
		"system":     systemPrompt,
		"messages":   []map[string]any{{"role": "user", "content": content}},
	}
	respBody, err := postJSON(ctx, p.httpClient, anthropicURL, map[string]string{
		"x-api-key":         p.apiKey,
		"anthropic-version": "2023-06-01",
	}, body, "anthropic")
	if err != nil {
		return "", err
	}
	var completion struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return "", fmt.Errorf("decode anthropic completion: %w", err)
	}
	for _, item := range completion.Content {
		if item.Type == "text" {
			return item.Text, nil
		}
	}
	return "", fmt.Errorf("anthropic returned no text content")
}

func (p *AnthropicProvider) GenerateNewsjackIdeas(ctx context.Context, systemPrompt, trendInput, language string) (*ports.PostIdeasResponse, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("ANTHROPIC_API_KEY is required")
	}
	text, err := p.message(ctx, buildNewsjackSystemPrompt(systemPrompt), []map[string]any{
		{"type": "text", "text": buildNewsjackUserPrompt(trendInput, language)},
	}, 3000)
	if err != nil {
		return nil, err
	}
	return parsePostIdeasResponse(text)
}

func (p *AnthropicProvider) CritiqueDraft(ctx context.Context, clientProfile, draftText string, draftImage []byte, language string) (*ports.DraftCritique, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("ANTHROPIC_API_KEY is required")
	}
	content := []map[string]any{}
	if len(draftImage) > 0 {
		content = append(content, map[string]any{
			"type": "image",
			"source": map[string]string{
				"type":       "base64",
				"media_type": detectImageMIME(draftImage),
				"data":       base64.StdEncoding.EncodeToString(draftImage),
			},
		})
	}
	content = append(content, map[string]any{"type": "text", "text": buildCritiqueUserPrompt(draftText, len(draftImage) > 0, language)})
	text, err := p.message(ctx, buildCritiqueSystemPrompt(clientProfile), content, 1200)
	if err != nil {
		return nil, err
	}
	return newCritique(text, nil, "anthropic")
}
