package application

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

type recordingUsage struct {
	events  []domain.UsageEvent
	refunds []domain.UsageEvent
}

func (r *recordingUsage) Record(_ context.Context, event domain.UsageEvent) error {
	r.events = append(r.events, event)
	return nil
}

func (r *recordingUsage) Report(context.Context, int64, domain.UsageBounds) (*domain.UsageReport, error) {
	return &domain.UsageReport{}, nil
}

func (r *recordingUsage) Refund(_ context.Context, userID int64, costUSD float64, provider string) error {
	r.refunds = append(r.refunds, domain.UsageEvent{
		UserID:   userID,
		Kind:     domain.UsageKindVideo,
		Provider: provider,
		CostUSD:  -costUSD,
	})
	return nil
}

func newBilledStudio(balance float64) (*VideoStudio, *recordingUsage) {
	usage := &recordingUsage{}
	v := NewVideoStudio(nil, nil, nil, nil, nil, nil)
	v.SetBilling(fakeAccounts{balance: balance}, usage)
	return v, usage
}

// One minute of source video costs videoStudioPricePerMinuteUSD and lands in
// the ledger as video spend so it shows up in /usage.
func TestVideoStudioChargesPerMinute(t *testing.T) {
	v, usage := newBilledStudio(1)
	project := &domain.VideoProject{ID: 1, UserID: 7, DurationSeconds: 600}

	if _, err := v.chargeStudio(context.Background(), project); err != nil {
		t.Fatalf("chargeStudio: %v", err)
	}
	if len(usage.events) != 1 {
		t.Fatalf("events = %d, want 1", len(usage.events))
	}
	event := usage.events[0]
	if event.UserID != 7 || event.Kind != domain.UsageKindVideo || event.Provider != "videostudio" {
		t.Fatalf("event = %+v", event)
	}
	if math.Abs(event.CostUSD-0.10) > 1e-9 {
		t.Fatalf("cost = %v, want 0.10 for 10 minutes", event.CostUSD)
	}
}

func TestVideoStudioRefusesWithoutCredit(t *testing.T) {
	v, usage := newBilledStudio(0.05)
	_, err := v.chargeStudio(context.Background(), &domain.VideoProject{UserID: 7, DurationSeconds: 600})
	if !errors.Is(err, domain.ErrInsufficientCredit) {
		t.Fatalf("err = %v, want insufficient credit", err)
	}
	if len(usage.events) != 0 {
		t.Fatalf("charged despite failing the balance check: %+v", usage.events)
	}
}

// Without billing wired (tests, local dev) the studio stays free.
func TestVideoStudioUnbilledWithoutBilling(t *testing.T) {
	v := NewVideoStudio(nil, nil, nil, nil, nil, nil)
	if _, err := v.chargeStudio(context.Background(), &domain.VideoProject{UserID: 7, DurationSeconds: 600}); err != nil {
		t.Fatalf("chargeStudio: %v", err)
	}
}

type recordingRunner struct {
	calls   int
	lastReq ports.VideoTaskRequest
}

func (r *recordingRunner) RunVideoTask(_ context.Context, req ports.VideoTaskRequest) (*ports.VideoTaskResponse, error) {
	r.calls++
	r.lastReq = req
	return &ports.VideoTaskResponse{Text: `{"ok":true}`}, nil
}

// Translation and analysis prefer their dedicated cheap model and fall back
// to the main LLM only when it is not configured.
func TestVideoStudioUsesDedicatedRunners(t *testing.T) {
	v := NewVideoStudio(nil, nil, nil, nil, nil, nil)
	runner := &recordingRunner{}
	v.SetTranslationLLM(runner)
	v.SetAnalysisLLM(runner)

	if _, err := v.runTranslation(context.Background(), ports.VideoTaskRequest{UserPrompt: "translate"}); err != nil {
		t.Fatalf("runTranslation: %v", err)
	}
	if _, err := v.runAnalysis(context.Background(), ports.VideoTaskRequest{UserPrompt: "analyse"}); err != nil {
		t.Fatalf("runAnalysis: %v", err)
	}
	if runner.calls != 2 {
		t.Fatalf("dedicated runner calls = %d, want 2", runner.calls)
	}

	// No dedicated runner and no main LLM: a clear error, not a panic.
	empty := NewVideoStudio(nil, nil, nil, nil, nil, nil)
	if _, err := empty.runTranslation(context.Background(), ports.VideoTaskRequest{}); err == nil {
		t.Fatal("expected an error without any LLM")
	}
}

// The model picker is built from the registered providers, so DeepSeek
// appears without touching the generate flow.
func TestLLMChoiceRowsIncludeDeepSeek(t *testing.T) {
	uc, _, _, _, _, _, _ := newActivationBot(t, &fakeIdeasLLM{})
	uc.SetLLMProviders(map[string]ports.LLMProvider{
		ports.LLMProviderOpenAI:   &fakeIdeasLLM{},
		ports.LLMProviderGemini:   &fakeIdeasLLM{},
		ports.LLMProviderDeepSeek: &fakeIdeasLLM{},
	})

	rows := uc.llmChoiceRows(i18n.English, 4)
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	wantOrder := []string{ports.LLMProviderDeepSeek, ports.LLMProviderGemini, ports.LLMProviderOpenAI}
	for i, want := range wantOrder {
		if got := rows[i][0].CallbackData; got != cbPostLLM+":4:"+want {
			t.Fatalf("row %d callback = %q, want %s", i, got, want)
		}
	}
	if got := rows[0][0].Text; !strings.Contains(got, "DeepSeek") {
		t.Fatalf("deepseek label = %q", got)
	}
}

// Charging happens when the project is created (once per upload), not in
// the processing job, which River may retry.
func TestVideoStudioChargesOnProjectCreation(t *testing.T) {
	studio, _ := newUploadTestStudio(t)
	usage := &recordingUsage{}
	studio.SetBilling(fakeAccounts{balance: 1}, usage)
	ctx := context.Background()

	project, err := studio.createProjectFromSource(ctx, 7, nil, "clip.mp4", domain.VideoShortsOptions{},
		t.TempDir(), filepath.Join(t.TempDir(), "clip.mp4"), 1024)
	if err != nil {
		t.Fatalf("createProjectFromSource: %v", err)
	}
	if project.DurationSeconds != 60 {
		t.Fatalf("duration = %v, want 60 from the probe", project.DurationSeconds)
	}
	if len(usage.events) != 1 || math.Abs(usage.events[0].CostUSD-0.01) > 1e-9 {
		t.Fatalf("events = %+v, want one $0.01 charge", usage.events)
	}
	// The create response has to carry the amount: the web app shows it the
	// moment the upload lands, before any page reload.
	if math.Abs(project.ChargedUSD-0.01) > 1e-9 {
		t.Fatalf("project.ChargedUSD = %v, want 0.01", project.ChargedUSD)
	}
}

// failingTranscribe makes the pipeline fail after the charge, which is the
// path a refund has to cover.
type failingTranscribe struct{ fakeVideoProcessor }

func (failingTranscribe) Transcribe(context.Context, string, string, string, func(int)) (*domain.VideoTranscript, error) {
	return nil, errors.New("whisper exploded")
}

func TestVideoStudioRefundsOnFinalAttemptOnly(t *testing.T) {
	ctx := context.Background()
	projects := newFakeVideoProjectRepository()
	usage := &recordingUsage{}
	v := NewVideoStudio(projects, nil, failingTranscribe{}, nil, nil, nil)
	v.SetBilling(fakeAccounts{balance: 1}, usage)

	project := &domain.VideoProject{UserID: 7, SourcePath: filepath.Join(t.TempDir(), "clip.mp4")}
	if err := projects.Create(ctx, project); err != nil {
		t.Fatal(err)
	}
	if err := projects.SetChargedAmount(ctx, project.ID, 0.10); err != nil {
		t.Fatal(err)
	}

	// A transient failure is retried, so it must not refund yet.
	if err := v.ProcessProject(ctx, project.ID, false); err == nil {
		t.Fatal("expected the first attempt to fail")
	}
	if len(usage.refunds) != 0 {
		t.Fatalf("refunded before the final attempt: %+v", usage.refunds)
	}

	// The last attempt is permanent: the charge comes back once.
	if err := v.ProcessProject(ctx, project.ID, true); err == nil {
		t.Fatal("expected the final attempt to fail")
	}
	if err := v.ProcessProject(ctx, project.ID, true); err == nil {
		t.Fatal("expected a repeated final attempt to fail")
	}
	if len(usage.refunds) != 1 {
		t.Fatalf("refunds = %+v, want exactly one", usage.refunds)
	}
	if got := usage.refunds[0]; got.UserID != 7 || got.Provider != "videostudio_refund" || math.Abs(got.CostUSD+0.10) > 1e-9 {
		t.Fatalf("refund event = %+v", got)
	}
}
