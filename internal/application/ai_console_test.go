package application

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/aiagent"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// --- fakes -----------------------------------------------------------------

type fakeAISessions struct {
	sessions map[int64]*domain.AISession
	messages map[int64][]domain.AIMessage
	actions  map[int64]*domain.AIAction
	nextID   int64
}

func newFakeAISessions() *fakeAISessions {
	return &fakeAISessions{
		sessions: map[int64]*domain.AISession{},
		messages: map[int64][]domain.AIMessage{},
		actions:  map[int64]*domain.AIAction{},
	}
}

func (f *fakeAISessions) CreateSession(_ context.Context, s *domain.AISession) error {
	f.nextID++
	s.ID = f.nextID
	s.Status = "open"
	f.sessions[s.ID] = s
	return nil
}

func (f *fakeAISessions) FindSession(_ context.Context, id int64) (*domain.AISession, error) {
	s, ok := f.sessions[id]
	if !ok {
		return nil, domain.ErrAISessionNotFound
	}
	return s, nil
}

func (f *fakeAISessions) LatestOpenSession(_ context.Context, userID int64) (*domain.AISession, error) {
	var newest *domain.AISession
	for _, s := range f.sessions {
		if s.UserID == userID && s.Status == "open" {
			if newest == nil || s.ID > newest.ID {
				newest = s
			}
		}
	}
	if newest == nil {
		return nil, domain.ErrAISessionNotFound
	}
	return newest, nil
}

func (f *fakeAISessions) CloseSession(_ context.Context, id int64) error {
	if s, ok := f.sessions[id]; ok {
		s.Status = "closed"
	}
	return nil
}

func (f *fakeAISessions) TouchSession(context.Context, int64) error { return nil }

func (f *fakeAISessions) AppendMessage(_ context.Context, m *domain.AIMessage) error {
	f.nextID++
	m.ID = f.nextID
	f.messages[m.SessionID] = append(f.messages[m.SessionID], *m)
	return nil
}

func (f *fakeAISessions) Messages(_ context.Context, sessionID int64, limit int) ([]domain.AIMessage, error) {
	out := f.messages[sessionID]
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func (f *fakeAISessions) CreateAction(_ context.Context, a *domain.AIAction) error {
	f.nextID++
	a.ID = f.nextID
	a.Status = domain.AIActionPending
	f.actions[a.ID] = a
	return nil
}

func (f *fakeAISessions) FindAction(_ context.Context, id int64) (*domain.AIAction, error) {
	a, ok := f.actions[id]
	if !ok {
		return nil, domain.ErrAIActionNotFound
	}
	return a, nil
}

func (f *fakeAISessions) PendingAction(_ context.Context, sessionID int64) (*domain.AIAction, error) {
	for _, a := range f.actions {
		if a.SessionID == sessionID && a.Status == domain.AIActionPending {
			return a, nil
		}
	}
	return nil, domain.ErrAIActionNotFound
}

func (f *fakeAISessions) SetActionMessage(context.Context, int64, int64) error { return nil }

func (f *fakeAISessions) RecordActionResult(_ context.Context, id int64, status, result string) error {
	if a, ok := f.actions[id]; ok {
		a.Status = status
		a.Result = result
	}
	return nil
}

func (f *fakeAISessions) DecideAction(_ context.Context, id int64, status, result string) (bool, error) {
	a, ok := f.actions[id]
	if !ok || a.Status != domain.AIActionPending {
		return false, nil
	}
	a.Status = status
	a.Result = result
	return true, nil
}

// scriptedModel returns queued completions in order.
type scriptedModel struct {
	completions []*aiagent.Completion
	calls       int
	seenTools   []string
}

func (m *scriptedModel) Complete(_ context.Context, _ []aiagent.ChatMessage, tools []aiagent.Tool) (*aiagent.Completion, error) {
	if m.calls == 0 {
		for _, tool := range tools {
			m.seenTools = append(m.seenTools, tool.Name)
		}
	}
	if m.calls >= len(m.completions) {
		return &aiagent.Completion{Content: "(script exhausted)"}, nil
	}
	c := m.completions[m.calls]
	m.calls++
	return c, nil
}

func (m *scriptedModel) Enabled() bool { return true }
func (m *scriptedModel) Model() string { return "test-model" }

func testConsole(t *testing.T, model *scriptedModel) (*AIConsole, *fakeAISessions) {
	t.Helper()
	sessions := newFakeAISessions()
	registry := aiagent.NewRegistry(aiagent.Config{RepoRoot: t.TempDir(), ServicePrefix: "smm-"})
	console := NewAIConsole(sessions, model, registry)
	console.SetAllowlist([]int64{42})
	return console, sessions
}

// --- tests -----------------------------------------------------------------

func TestAIConsoleRefusesNonAllowlistedUser(t *testing.T) {
	console, _ := testConsole(t, &scriptedModel{})
	if console.Allowed(999) {
		t.Fatal("a non-allowlisted user was accepted")
	}
	if !console.Allowed(42) {
		t.Fatal("an allowlisted user was rejected")
	}
}

// The core safety property: a mutating tool call must never execute on the
// model's say-so. It must park as a pending action and stop.
func TestAIConsoleParksMutatingCallForApproval(t *testing.T) {
	model := &scriptedModel{completions: []*aiagent.Completion{{
		ToolCalls: []domain.AIToolCall{{
			ID:        "call_1",
			Name:      "run_command",
			Arguments: `{"command":"rm -rf /tmp/please-dont","reason":"test"}`,
		}},
	}}}
	console, sessions := testConsole(t, model)

	user := &domain.User{ID: 7, TelegramID: 42}
	reply, err := console.Ask(context.Background(), user, 42, "clean up")
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if reply.PendingActionID == 0 {
		t.Fatal("mutating call ran without approval")
	}
	if !strings.Contains(reply.PendingSummary, "rm -rf /tmp/please-dont") {
		t.Fatalf("approval prompt does not show the command: %q", reply.PendingSummary)
	}

	var pending int
	for _, a := range sessions.actions {
		if a.Status == domain.AIActionPending {
			pending++
		}
	}
	if pending != 1 {
		t.Fatalf("pending actions = %d, want 1", pending)
	}
}

// Read-only tools run inline and the loop continues to a final answer.
func TestAIConsoleRunsReadOnlyToolInline(t *testing.T) {
	model := &scriptedModel{completions: []*aiagent.Completion{
		{ToolCalls: []domain.AIToolCall{{ID: "c1", Name: "list_files", Arguments: `{"path":"."}`}}},
		{Content: "Here is the listing."},
	}}
	console, _ := testConsole(t, model)
	user := &domain.User{ID: 7, TelegramID: 42}

	reply, err := console.Ask(context.Background(), user, 42, "what files are here?")
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if reply.PendingActionID != 0 {
		t.Fatal("a read-only tool asked for approval")
	}
	if reply.Text != "Here is the listing." {
		t.Fatalf("text = %q", reply.Text)
	}
	if model.calls != 2 {
		t.Fatalf("model calls = %d, want 2 (tool then answer)", model.calls)
	}
}

// Approving runs the tool once. A second tap must not run it again.
func TestAIConsoleApproveIsExactlyOnce(t *testing.T) {
	model := &scriptedModel{completions: []*aiagent.Completion{
		{ToolCalls: []domain.AIToolCall{{ID: "c1", Name: "run_command", Arguments: `{"command":"echo hello"}`}}},
		{Content: "Ran it."},
	}}
	console, _ := testConsole(t, model)
	user := &domain.User{ID: 7, TelegramID: 42}
	ctx := context.Background()

	reply, err := console.Ask(ctx, user, 42, "say hello")
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}

	applied, ok, err := console.Approve(ctx, user, reply.PendingActionID)
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if !ok {
		t.Fatal("first approve was not applied")
	}
	if applied == nil || applied.Text != "Ran it." {
		t.Fatalf("reply = %+v", applied)
	}

	_, ok, err = console.Approve(ctx, user, reply.PendingActionID)
	if err != nil {
		t.Fatalf("second Approve: %v", err)
	}
	if ok {
		t.Fatal("second approve applied the action again")
	}
}

func TestAIConsoleRejectDoesNotRun(t *testing.T) {
	model := &scriptedModel{completions: []*aiagent.Completion{
		{ToolCalls: []domain.AIToolCall{{ID: "c1", Name: "run_command", Arguments: `{"command":"touch /tmp/should-not-exist"}`}}},
		{Content: "Understood, I will not run it."},
	}}
	console, sessions := testConsole(t, model)
	user := &domain.User{ID: 7, TelegramID: 42}
	ctx := context.Background()

	reply, err := console.Ask(ctx, user, 42, "create a file")
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}
	_, ok, err := console.Reject(ctx, user, reply.PendingActionID)
	if err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if !ok {
		t.Fatal("reject was not applied")
	}
	action := sessions.actions[reply.PendingActionID]
	if action.Status != domain.AIActionRejected {
		t.Fatalf("status = %q, want rejected", action.Status)
	}
	if action.Result == "" || strings.Contains(action.Result, "should-not-exist") {
		t.Fatalf("rejected action carries a suspicious result: %q", action.Result)
	}
}

// Another user must not be able to approve someone else's action.
func TestAIConsoleApproveRejectsForeignAction(t *testing.T) {
	model := &scriptedModel{completions: []*aiagent.Completion{
		{ToolCalls: []domain.AIToolCall{{ID: "c1", Name: "run_command", Arguments: `{"command":"echo hi"}`}}},
	}}
	console, _ := testConsole(t, model)
	ctx := context.Background()

	owner := &domain.User{ID: 7, TelegramID: 42}
	reply, err := console.Ask(ctx, owner, 42, "say hi")
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}

	other := &domain.User{ID: 8, TelegramID: 43}
	if _, _, err := console.Approve(ctx, other, reply.PendingActionID); !errors.Is(err, domain.ErrAIActionNotFound) {
		t.Fatalf("err = %v, want ErrAIActionNotFound", err)
	}
}

// The model is told which tools exist and which need approval.
func TestAIConsoleExposesToolCatalogue(t *testing.T) {
	model := &scriptedModel{completions: []*aiagent.Completion{{Content: "ok"}}}
	console, _ := testConsole(t, model)
	user := &domain.User{ID: 7, TelegramID: 42}
	if _, err := console.Ask(context.Background(), user, 42, "hi"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	want := map[string]bool{"system_status": false, "read_logs": false, "db_query": false, "run_command": false}
	for _, name := range model.seenTools {
		if _, ok := want[name]; ok {
			want[name] = true
		}
	}
	for name, seen := range want {
		if !seen {
			t.Errorf("tool %q was not offered to the model", name)
		}
	}
}

// The audit trail must record what the command actually printed, not just
// that it was approved. An earlier version called the decision gate twice and
// the second call was a no-op, so results were always empty.
func TestAIConsoleRecordsActionResult(t *testing.T) {
	model := &scriptedModel{completions: []*aiagent.Completion{
		{ToolCalls: []domain.AIToolCall{{ID: "c1", Name: "run_command", Arguments: `{"command":"echo audit-trail"}`}}},
		{Content: "done"},
	}}
	console, sessions := testConsole(t, model)
	user := &domain.User{ID: 7, TelegramID: 42}
	ctx := context.Background()

	reply, err := console.Ask(ctx, user, 42, "echo something")
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if _, _, err := console.Approve(ctx, user, reply.PendingActionID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	action := sessions.actions[reply.PendingActionID]
	if action.Status != domain.AIActionApproved {
		t.Fatalf("status = %q", action.Status)
	}
	if !strings.Contains(action.Result, "audit-trail") {
		t.Fatalf("recorded result = %q, want the command output", action.Result)
	}
}

// A repeated decision should say so rather than returning an empty reply.
func TestAIConsoleRepeatDecisionExplains(t *testing.T) {
	model := &scriptedModel{completions: []*aiagent.Completion{
		{ToolCalls: []domain.AIToolCall{{ID: "c1", Name: "run_command", Arguments: `{"command":"echo once"}`}}},
		{Content: "ok"},
	}}
	console, _ := testConsole(t, model)
	user := &domain.User{ID: 7, TelegramID: 42}
	ctx := context.Background()

	reply, err := console.Ask(ctx, user, 42, "run once")
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if _, _, err := console.Approve(ctx, user, reply.PendingActionID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	again, applied, err := console.Approve(ctx, user, reply.PendingActionID)
	if err != nil {
		t.Fatalf("second Approve: %v", err)
	}
	if applied {
		t.Fatal("second approve applied again")
	}
	if again == nil || again.Text == "" {
		t.Fatal("second approve returned an empty reply")
	}
}

// assertTranscriptValid enforces the rule the model provider enforces: every
// tool_call in an assistant message must be answered exactly once, and no tool
// message may answer a call that does not exist. Violating it is a 400 on the
// *next* request, so it has to be checked after every turn.
func assertTranscriptValid(t *testing.T, sessions *fakeAISessions, sessionID int64) {
	t.Helper()
	answered := map[string]int{}
	for _, m := range sessions.messages[sessionID] {
		if m.Role == domain.AIRoleTool {
			answered[m.ToolCallID]++
		}
	}
	for _, m := range sessions.messages[sessionID] {
		if m.Role != domain.AIRoleAssistant {
			continue
		}
		for _, call := range m.ToolCalls {
			switch answered[call.ID] {
			case 0:
				t.Errorf("assistant message %d: tool call %s (%s) has no answer", m.ID, call.ID, call.Name)
			case 1:
				// fine
			default:
				t.Errorf("assistant message %d: tool call %s answered %d times", m.ID, call.ID, answered[call.ID])
			}
		}
	}
	for id := range answered {
		found := false
		for _, m := range sessions.messages[sessionID] {
			for _, call := range m.ToolCalls {
				if call.ID == id {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("tool message answers unknown call %s", id)
		}
	}
}

// Models ask for several tools at once. The first version returned as soon as
// it hit a mutating call, leaving the siblings unanswered — which made the very
// next request fail with "An assistant message with 'tool_calls' must be
// followed by tool messages responding to each 'tool_call_id'".
func TestAIConsoleAnswersEveryParallelToolCall(t *testing.T) {
	model := &scriptedModel{completions: []*aiagent.Completion{
		{ToolCalls: []domain.AIToolCall{
			{ID: "call_a", Name: "list_files", Arguments: `{"path":"."}`},
			{ID: "call_b", Name: "run_command", Arguments: `{"command":"hostname"}`},
			{ID: "call_c", Name: "run_command", Arguments: `{"command":"whoami"}`},
		}},
	}}
	console, sessions := testConsole(t, model)
	user := &domain.User{ID: 7, TelegramID: 42}
	ctx := context.Background()

	reply, err := console.Ask(ctx, user, 42, "three things please")
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if reply.PendingActionID == 0 {
		t.Fatal("expected the mutating call to be parked")
	}

	assertTranscriptValid(t, sessions, 1)

	// Exactly one action may wait at a time; the third call must have been
	// answered as deferred rather than silently dropped.
	pending := 0
	for _, a := range sessions.actions {
		if a.Status == domain.AIActionPending {
			pending++
		}
	}
	if pending != 1 {
		t.Fatalf("pending actions = %d, want 1", pending)
	}
}

// The parked call is answered with "queued", so approving must not answer it a
// second time (a duplicate tool_call_id is also a 400).
func TestAIConsoleApproveKeepsTranscriptValid(t *testing.T) {
	model := &scriptedModel{completions: []*aiagent.Completion{
		{ToolCalls: []domain.AIToolCall{
			{ID: "call_a", Name: "run_command", Arguments: `{"command":"echo one"}`},
			{ID: "call_b", Name: "system_status", Arguments: `{}`},
		}},
		{Content: "Done."},
	}}
	console, sessions := testConsole(t, model)
	user := &domain.User{ID: 7, TelegramID: 42}
	ctx := context.Background()

	reply, err := console.Ask(ctx, user, 42, "do two things")
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}
	assertTranscriptValid(t, sessions, 1)

	if _, _, err := console.Approve(ctx, user, reply.PendingActionID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	assertTranscriptValid(t, sessions, 1)
}

// Rejecting must also keep the transcript valid.
func TestAIConsoleRejectKeepsTranscriptValid(t *testing.T) {
	model := &scriptedModel{completions: []*aiagent.Completion{
		{ToolCalls: []domain.AIToolCall{
			{ID: "call_a", Name: "run_command", Arguments: `{"command":"echo nope"}`},
		}},
		{Content: "Fine."},
	}}
	console, sessions := testConsole(t, model)
	user := &domain.User{ID: 7, TelegramID: 42}
	ctx := context.Background()

	reply, err := console.Ask(ctx, user, 42, "run something")
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if _, _, err := console.Reject(ctx, user, reply.PendingActionID); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	assertTranscriptValid(t, sessions, 1)
}
