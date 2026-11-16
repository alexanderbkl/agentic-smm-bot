package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/aiagent"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// AIConsole is the "talk to the agent" feature: a chat session that can
// inspect and operate this server.
//
// Safety model, in one paragraph: the model may read freely (status, logs,
// read-only SQL, git, files) but may not change anything without a human tap.
// A mutating tool call is parked as a pending action and the owner approves
// the exact command, so content the model reads — log lines, database rows,
// user messages — cannot be used to make it act on its own. That distinction
// is the entire reason this feature is safe to expose over Telegram.
// ModelCompleter is the subset of aiagent.Client the console needs. It is an
// interface so tests can drive the loop without calling a real model.
type ModelCompleter interface {
	Complete(ctx context.Context, messages []aiagent.ChatMessage, tools []aiagent.Tool) (*aiagent.Completion, error)
	Enabled() bool
	Model() string
}

type AIConsole struct {
	sessions ports.AIConsoleRepository
	agent    ModelCompleter
	tools    *aiagent.Registry
	// allowed is the Telegram allowlist. It is deliberately separate from the
	// admin role: promoting someone to admin grants the admin panel, not the
	// machine.
	allowed map[int64]bool
	// maxSteps bounds one turn so a tool loop cannot spin forever.
	maxSteps int
	// historyLimit bounds how much of the conversation is replayed.
	historyLimit int
}

// NewAIConsole builds the console. agent may be nil, which disables it.
func NewAIConsole(sessions ports.AIConsoleRepository, agent ModelCompleter, tools *aiagent.Registry) *AIConsole {
	return &AIConsole{
		sessions:     sessions,
		agent:        agent,
		tools:        tools,
		allowed:      map[int64]bool{},
		maxSteps:     8,
		historyLimit: 40,
	}
}

// SetAllowlist restricts the console to these Telegram IDs.
func (c *AIConsole) SetAllowlist(ids []int64) {
	c.allowed = map[int64]bool{}
	for _, id := range ids {
		c.allowed[id] = true
	}
}

// Enabled reports whether the console can run at all.
func (c *AIConsole) Enabled() bool {
	return c != nil && c.agent != nil && c.agent.Enabled() && c.sessions != nil && c.tools != nil
}

// Allowed reports whether this Telegram user may use the console.
func (c *AIConsole) Allowed(telegramID int64) bool {
	return c != nil && c.allowed[telegramID]
}

// Model is the model name shown in the UI.
func (c *AIConsole) Model() string {
	if c == nil || c.agent == nil {
		return ""
	}
	return c.agent.Model()
}

// AIReply is what the transport should send back to the user.
type AIReply struct {
	Text string
	// PendingActionID is non-zero when the agent proposed something that
	// needs approval; the transport renders approve/reject buttons for it.
	PendingActionID int64
	// PendingSummary is the human-readable description of that action.
	PendingSummary string
	// PendingTool is the tool name, for display.
	PendingTool string
}

// EnsureSession returns the user's open session, creating one if needed.
func (c *AIConsole) EnsureSession(ctx context.Context, user *domain.User, chatID int64) (*domain.AISession, error) {
	session, err := c.sessions.LatestOpenSession(ctx, user.ID)
	if err == nil {
		return session, nil
	}
	if !errors.Is(err, domain.ErrAISessionNotFound) {
		return nil, err
	}
	fresh := &domain.AISession{UserID: user.ID, ChatID: chatID, Title: "console"}
	if err := c.sessions.CreateSession(ctx, fresh); err != nil {
		return nil, err
	}
	return fresh, nil
}

// ResetSession closes the current session so the next message starts clean.
func (c *AIConsole) ResetSession(ctx context.Context, user *domain.User) error {
	session, err := c.sessions.LatestOpenSession(ctx, user.ID)
	if errors.Is(err, domain.ErrAISessionNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return c.sessions.CloseSession(ctx, session.ID)
}

// Ask appends the user's message and runs the agent loop.
func (c *AIConsole) Ask(ctx context.Context, user *domain.User, chatID int64, text string) (*AIReply, error) {
	if !c.Enabled() {
		return nil, fmt.Errorf("the AI console is not configured")
	}
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("empty message")
	}
	session, err := c.EnsureSession(ctx, user, chatID)
	if err != nil {
		return nil, err
	}
	if err := c.sessions.AppendMessage(ctx, &domain.AIMessage{
		SessionID: session.ID,
		Role:      domain.AIRoleUser,
		Content:   strings.TrimSpace(text),
	}); err != nil {
		return nil, err
	}
	return c.run(ctx, session)
}

// Approve executes a pending action and resumes the conversation with its
// result. It returns applied=false when the action was already decided, so a
// double tap cannot run a command twice.
func (c *AIConsole) Approve(ctx context.Context, user *domain.User, actionID int64) (*AIReply, bool, error) {
	action, session, err := c.loadAction(ctx, user, actionID)
	if err != nil {
		return nil, false, err
	}
	tool, ok := c.tools.Get(action.Tool)
	if !ok {
		return nil, false, fmt.Errorf("unknown tool %q", action.Tool)
	}

	// Decide first: this is the atomic gate that makes a double tap safe.
	won, err := c.sessions.DecideAction(ctx, action.ID, domain.AIActionApproved, "")
	if err != nil {
		return nil, false, err
	}
	if !won {
		return &AIReply{Text: "That action was already handled."}, false, nil
	}

	runCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	result, runErr := tool.Run(runCtx, action.Args)
	finalStatus := domain.AIActionApproved
	if runErr != nil {
		result = fmt.Sprintf("error: %v\n%s", runErr, result)
		finalStatus = domain.AIActionFailed
	}
	// Record what actually happened: the gate above already flipped the row
	// out of pending, so this is a plain update, not a second decision.
	if err := c.sessions.RecordActionResult(ctx, action.ID, finalStatus, result); err != nil {
		log.Printf("ai console: record result for action %d: %v", action.ID, err)
	}
	log.Printf("ai console: user=%d approved action=%d tool=%s err=%v", user.ID, action.ID, action.Tool, runErr)

	// Feed the result back to the model as the tool's return value.
	if err := c.sessions.AppendMessage(ctx, &domain.AIMessage{
		SessionID:  session.ID,
		Role:       domain.AIRoleTool,
		Content:    result,
		ToolName:   action.Tool,
		ToolCallID: toolCallIDForAction(action),
	}); err != nil {
		return nil, true, err
	}
	reply, err := c.run(ctx, session)
	return reply, true, err
}

// Reject marks a pending action rejected and tells the model so.
func (c *AIConsole) Reject(ctx context.Context, user *domain.User, actionID int64) (*AIReply, bool, error) {
	action, session, err := c.loadAction(ctx, user, actionID)
	if err != nil {
		return nil, false, err
	}
	won, err := c.sessions.DecideAction(ctx, action.ID, domain.AIActionRejected, "rejected by the owner")
	if err != nil {
		return nil, false, err
	}
	if !won {
		return &AIReply{Text: "That action was already handled."}, false, nil
	}
	if err := c.sessions.AppendMessage(ctx, &domain.AIMessage{
		SessionID:  session.ID,
		Role:       domain.AIRoleTool,
		Content:    "The owner rejected this action. Do not retry it; ask what to do instead.",
		ToolName:   action.Tool,
		ToolCallID: toolCallIDForAction(action),
	}); err != nil {
		return nil, true, err
	}
	reply, err := c.run(ctx, session)
	return reply, true, err
}

// Pending returns the session's pending action, if any, so the transport can
// re-offer the buttons after a restart.
func (c *AIConsole) Pending(ctx context.Context, user *domain.User) (*domain.AIAction, error) {
	session, err := c.sessions.LatestOpenSession(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	action, err := c.sessions.PendingAction(ctx, session.ID)
	if errors.Is(err, domain.ErrAIActionNotFound) {
		return nil, nil
	}
	return action, err
}

func (c *AIConsole) loadAction(ctx context.Context, user *domain.User, actionID int64) (*domain.AIAction, *domain.AISession, error) {
	action, err := c.sessions.FindAction(ctx, actionID)
	if err != nil {
		return nil, nil, err
	}
	session, err := c.sessions.FindSession(ctx, action.SessionID)
	if err != nil {
		return nil, nil, err
	}
	if session.UserID != user.ID {
		// Same response as a missing action: do not reveal that it exists.
		return nil, nil, domain.ErrAIActionNotFound
	}
	return action, session, nil
}

// run is the agent loop: ask the model, execute read-only tools inline, and
// stop as soon as it proposes something that needs approval.
func (c *AIConsole) run(ctx context.Context, session *domain.AISession) (*AIReply, error) {
	history, err := c.sessions.Messages(ctx, session.ID, c.historyLimit)
	if err != nil {
		return nil, err
	}

	messages := []aiagent.ChatMessage{{Role: "system", Content: consoleSystemPrompt(c.tools)}}
	for _, m := range history {
		messages = append(messages, aiagent.ChatMessage{
			Role:       m.Role,
			Content:    m.Content,
			ToolCalls:  m.ToolCalls,
			ToolCallID: m.ToolCallID,
			Name:       m.ToolName,
		})
	}

	for step := 0; step < c.maxSteps; step++ {
		completion, err := c.agent.Complete(ctx, messages, c.tools.All())
		if err != nil {
			return nil, err
		}

		if len(completion.ToolCalls) == 0 {
			text := strings.TrimSpace(completion.Content)
			if text == "" {
				text = "(no reply)"
			}
			if err := c.sessions.AppendMessage(ctx, &domain.AIMessage{
				SessionID: session.ID,
				Role:      domain.AIRoleAssistant,
				Content:   text,
			}); err != nil {
				return nil, err
			}
			_ = c.sessions.TouchSession(ctx, session.ID)
			return &AIReply{Text: text}, nil
		}

		// Record the assistant turn (with its tool calls) so a resumed loop
		// replays exactly what the model asked for.
		if err := c.sessions.AppendMessage(ctx, &domain.AIMessage{
			SessionID: session.ID,
			Role:      domain.AIRoleAssistant,
			Content:   completion.Content,
			ToolCalls: completion.ToolCalls,
		}); err != nil {
			return nil, err
		}
		messages = append(messages, aiagent.ChatMessage{
			Role:      domain.AIRoleAssistant,
			Content:   completion.Content,
			ToolCalls: completion.ToolCalls,
		})

		for _, call := range completion.ToolCalls {
			args := decodeArgs(call.Arguments)
			tool, ok := c.tools.Get(call.Name)
			if !ok {
				result := fmt.Sprintf("unknown tool %q", call.Name)
				messages = append(messages, toolMessage(call, result))
				_ = c.sessions.AppendMessage(ctx, &domain.AIMessage{
					SessionID: session.ID, Role: domain.AIRoleTool,
					Content: result, ToolName: call.Name, ToolCallID: call.ID,
				})
				continue
			}

			if tool.Mutating {
				summary := aiagent.SummarizeToolCall(tool, args)
				action := &domain.AIAction{
					SessionID: session.ID,
					Tool:      call.Name,
					Summary:   summary,
					Args:      args,
				}
				// Stash the originating call id so the resumed turn can answer
				// it; kept inside args to avoid a schema change for one field.
				action.Args["__tool_call_id"] = call.ID
				if err := c.sessions.CreateAction(ctx, action); err != nil {
					return nil, err
				}
				_ = c.sessions.TouchSession(ctx, session.ID)
				return &AIReply{
					Text:            fmt.Sprintf("This needs your approval before it runs.\n\n%s", summary),
					PendingActionID: action.ID,
					PendingSummary:  summary,
					PendingTool:     call.Name,
				}, nil
			}

			runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			result, runErr := tool.Run(runCtx, args)
			cancel()
			if runErr != nil {
				result = fmt.Sprintf("error: %v\n%s", runErr, result)
			}
			if result == "" {
				result = "(no output)"
			}
			messages = append(messages, toolMessage(call, result))
			if err := c.sessions.AppendMessage(ctx, &domain.AIMessage{
				SessionID: session.ID, Role: domain.AIRoleTool,
				Content: result, ToolName: call.Name, ToolCallID: call.ID,
			}); err != nil {
				return nil, err
			}
		}
	}

	text := "I stopped after several steps without a final answer. Try narrowing the request."
	if err := c.sessions.AppendMessage(ctx, &domain.AIMessage{
		SessionID: session.ID, Role: domain.AIRoleAssistant, Content: text,
	}); err != nil {
		return nil, err
	}
	return &AIReply{Text: text}, nil
}

func toolMessage(call domain.AIToolCall, result string) aiagent.ChatMessage {
	return aiagent.ChatMessage{
		Role:       domain.AIRoleTool,
		Content:    result,
		ToolCallID: call.ID,
		Name:       call.Name,
	}
}

// toolCallIDForAction recovers the model's tool_call id for a parked action.
func toolCallIDForAction(action *domain.AIAction) string {
	if id, ok := action.Args["__tool_call_id"].(string); ok && id != "" {
		return id
	}
	return fmt.Sprintf("action-%d", action.ID)
}

func decodeArgs(raw string) map[string]any {
	args := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return args
	}
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		args["_raw"] = raw
	}
	return args
}

// consoleSystemPrompt tells the model where it is and what the rules are.
// The rules about approval are enforced in code, not just here.
func consoleSystemPrompt(tools *aiagent.Registry) string {
	var names []string
	for _, tool := range tools.All() {
		kind := "read-only"
		if tool.Mutating {
			kind = "needs approval"
		}
		names = append(names, fmt.Sprintf("- %s (%s)", tool.Name, kind))
	}
	return `You are the operations agent for autosmm.app, a small SaaS (Go backend, Next.js frontend, PostgreSQL, systemd) running on one Linux server. The owner is talking to you from Telegram.

How you work:
- Investigate before you answer. Use the read-only tools instead of guessing about this machine.
- Anything that changes state needs approval. When you call a mutating tool the system pauses and shows the owner the exact command; it runs only if they tap Approve. Do not claim you did something you only proposed.
- Prefer the smallest action that answers the question. Reading is cheap; restarting a service is not.
- Be brief and concrete. Telegram messages should be short. No filler, no restating the question.
- If a command fails, say what the error was and what you would try next.
- Never invent numbers. If you did not check, say you did not check.

Available tools:
` + strings.Join(names, "\n")
}
