package domain

import (
	"errors"
	"time"
)

// ErrAISessionNotFound is returned when a console session lookup finds no
// matching record (or the record belongs to another user).
var ErrAISessionNotFound = errors.New("ai session not found")

// ErrAIActionNotFound is returned when a pending approval no longer exists.
var ErrAIActionNotFound = errors.New("ai action not found")

// AI message roles. System prompts are assembled per turn and never stored.
const (
	AIRoleUser      = "user"
	AIRoleAssistant = "assistant"
	AIRoleTool      = "tool"
)

// AI action states. A mutating tool call is parked as pending until a human
// taps approve or reject.
const (
	AIActionPending  = "pending"
	AIActionApproved = "approved"
	AIActionRejected = "rejected"
	AIActionFailed   = "failed"
)

// AISession is one conversation with the console agent.
type AISession struct {
	ID        int64
	UserID    int64
	ChatID    int64
	Title     string
	Status    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// AIToolCall is one function call the model asked for, in [OI]-compatible
// shape so it can be replayed back to the API verbatim.
type AIToolCall struct {
	ID        string
	Name      string
	Arguments string // raw JSON
}

// AIMessage is one turn of the conversation.
type AIMessage struct {
	ID         int64
	SessionID  int64
	Role       string
	Content    string
	ToolName   string
	ToolCallID string
	ToolCalls  []AIToolCall
	CreatedAt  time.Time
}

// AIAction is a mutating tool call awaiting a human decision.
type AIAction struct {
	ID        int64
	SessionID int64
	Tool      string
	Summary   string
	Args      map[string]any
	Status    string
	Result    string
	MessageID int64
	CreatedAt time.Time
	DecidedAt *time.Time
}
