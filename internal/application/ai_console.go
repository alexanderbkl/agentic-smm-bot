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

// Provider names the environment variable that supplied the key, for startup
// logging. It never exposes the key itself.
func (c *AIConsole) Provider() string {
	if c == nil {
		return ""
	}
	if p, ok := c.agent.(interface{ Provider() string }); ok {
		return p.Provider()
	}
	return ""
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

	// The model's tool_call_id was already answered when the action was
	// queued (see run), and a call id may only be answered once. The decision
	// is therefore delivered as the owner speaking, which is what it is.
	if err := c.sessions.AppendMessage(ctx, &domain.AIMessage{
		SessionID: session.ID,
		Role:      domain.AIRoleUser,
		Content:   fmt.Sprintf("Owner APPROVED action #%d (%s). Output:\n\n%s", action.ID, action.Tool, result),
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
		SessionID: session.ID,
		Role:      domain.AIRoleUser,
		Content:   fmt.Sprintf("Owner REJECTED action #%d (%s). It did not run. Do not retry it; ask what to do instead.", action.ID, action.Tool),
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

		// Every tool call in this turn must be answered, even the one we park
		// for approval. Models routinely ask for several calls at once, and an
		// assistant message whose tool_call_ids are not all answered is
		// rejected outright on the next request:
		//   "An assistant message with 'tool_calls' must be followed by tool
		//    messages responding to each 'tool_call_id'."
		// So a parked action answers its own call with "queued", and the
		// decision arrives later as an owner message.
		var pending *domain.AIAction
		var pendingSummary, pendingTool string

		for _, call := range completion.ToolCalls {
			args := decodeArgs(call.Arguments)
			tool, ok := c.tools.Get(call.Name)
			if !ok {
				c.answerToolCall(ctx, session.ID, messages, &messages, call, fmt.Sprintf("unknown tool %q", call.Name))
				continue
			}

			if tool.Mutating {
				if pending != nil {
					// Only one action may wait at a time, otherwise the owner
					// sees a prompt for an action that is not the one they
					// think they are approving.
					result := fmt.Sprintf("Not executed: action #%d is already awaiting the owner's decision. Propose this again after that is decided.", pending.ID)
					c.answerToolCall(ctx, session.ID, messages, &messages, call, result)
					continue
				}
				summary := aiagent.SummarizeToolCall(tool, args)
				action := &domain.AIAction{
					SessionID: session.ID,
					Tool:      call.Name,
					Summary:   summary,
					Args:      args,
				}
				// Keep the originating call id for the audit trail.
				action.Args["__tool_call_id"] = call.ID
				if err := c.sessions.CreateAction(ctx, action); err != nil {
					return nil, err
				}
				pending = action
				pendingSummary = summary
				pendingTool = call.Name
				result := fmt.Sprintf("Queued for owner approval as action #%d. It has NOT run yet, and it may be rejected. The owner is shown:\n\n%s", action.ID, summary)
				c.answerToolCall(ctx, session.ID, messages, &messages, call, result)
				continue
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
			c.answerToolCall(ctx, session.ID, messages, &messages, call, result)
		}

		if pending != nil {
			_ = c.sessions.TouchSession(ctx, session.ID)
			return &AIReply{
				Text:            fmt.Sprintf("This needs your approval before it runs.\n\n%s", pendingSummary),
				PendingActionID: pending.ID,
				PendingSummary:  pendingSummary,
				PendingTool:     pendingTool,
			}, nil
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

// answerToolCall records one tool result in the transcript and in the
// in-flight message slice. Both must stay in step, otherwise the next request
// replays a history the model provider considers invalid.
func (c *AIConsole) answerToolCall(ctx context.Context, sessionID int64, _ []aiagent.ChatMessage, messages *[]aiagent.ChatMessage, call domain.AIToolCall, result string) {
	if result == "" {
		result = "(no output)"
	}
	*messages = append(*messages, toolMessage(call, result))
	if err := c.sessions.AppendMessage(ctx, &domain.AIMessage{
		SessionID: sessionID, Role: domain.AIRoleTool,
		Content: result, ToolName: call.Name, ToolCallID: call.ID,
	}); err != nil {
		log.Printf("ai console: record tool answer %s: %v", call.ID, err)
	}
}

func toolMessage(call domain.AIToolCall, result string) aiagent.ChatMessage {
	return aiagent.ChatMessage{
		Role:       domain.AIRoleTool,
		Content:    result,
		ToolCallID: call.ID,
		Name:       call.Name,
	}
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
