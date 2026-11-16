package aiagent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// defaultModel is the strongest generally available [OI] chat model with
// tool calling. Override with AI_CONSOLE_MODEL.
const defaultModel = "gpt-5.2"

const chatURL = "https://api.openai.com/v1/chat/completions"

// Client is a minimal [OI] chat-completions client with function calling.
// It is separate from internal/adapters/llm because the console needs the
// tool_calls round trip, which the content-only provider interface does not
// expose.
type Client struct {
	apiKey  string
	model   string
	baseURL string
	http    *http.Client
}

// NewClient reads OPENAI_API_KEY and AI_CONSOLE_MODEL from the environment.
func NewClient() *Client {
	model := strings.TrimSpace(os.Getenv("AI_CONSOLE_MODEL"))
	if model == "" {
		model = defaultModel
	}
	return &Client{
		apiKey:  os.Getenv("OPENAI_API_KEY"),
		model:   model,
		baseURL: chatURL,
		http:    &http.Client{Timeout: 180 * time.Second},
	}
}

// Enabled reports whether the console can call a model at all.
func (c *Client) Enabled() bool { return c != nil && c.apiKey != "" }

// Model returns the configured model name, for display.
func (c *Client) Model() string {
	if c == nil {
		return ""
	}
	return c.model
}

// ChatMessage is one turn sent to the model.
type ChatMessage struct {
	Role       string
	Content    string
	ToolCalls  []domain.AIToolCall
	ToolCallID string
	Name       string
}

// Completion is the model's reply: either text or tool calls.
type Completion struct {
	Content      string
	ToolCalls    []domain.AIToolCall
	FinishReason string
}

// Complete sends the conversation and available tools, returning the reply.
func (c *Client) Complete(ctx context.Context, messages []ChatMessage, tools []Tool) (*Completion, error) {
	if !c.Enabled() {
		return nil, fmt.Errorf("OPENAI_API_KEY is not configured")
	}

	payload := map[string]any{
		"model":                 c.model,
		"messages":              encodeMessages(messages),
		"max_completion_tokens": 4096,
	}
	if len(tools) > 0 {
		payload["tools"] = encodeTools(tools)
		payload["tool_choice"] = "auto"
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call model: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("model returned %d: %s", resp.StatusCode, truncate(string(raw), 600))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content   string `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return nil, fmt.Errorf("model returned no choices")
	}

	choice := parsed.Choices[0]
	out := &Completion{Content: choice.Message.Content, FinishReason: choice.FinishReason}
	for _, call := range choice.Message.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, domain.AIToolCall{
			ID:        call.ID,
			Name:      call.Function.Name,
			Arguments: call.Function.Arguments,
		})
	}
	return out, nil
}

func encodeMessages(messages []ChatMessage) []map[string]any {
	out := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		entry := map[string]any{"role": m.Role}
		if m.Content != "" {
			entry["content"] = m.Content
		} else if m.Role != domain.AIRoleAssistant {
			entry["content"] = ""
		}
		if m.Role == domain.AIRoleAssistant && len(m.ToolCalls) > 0 {
			calls := make([]map[string]any, 0, len(m.ToolCalls))
			for _, call := range m.ToolCalls {
				calls = append(calls, map[string]any{
					"id":   call.ID,
					"type": "function",
					"function": map[string]any{
						"name":      call.Name,
						"arguments": call.Arguments,
					},
				})
			}
			entry["tool_calls"] = calls
		}
		if m.Role == domain.AIRoleTool {
			entry["tool_call_id"] = m.ToolCallID
			if m.Name != "" {
				entry["name"] = m.Name
			}
		}
		out = append(out, entry)
	}
	return out
}

func encodeTools(tools []Tool) []map[string]any {
	out := make([]map[string]any, 0, len(tools))
	for _, tool := range tools {
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        tool.Name,
				"description": tool.Description,
				"parameters":  tool.Parameters,
			},
		})
	}
	return out
}
