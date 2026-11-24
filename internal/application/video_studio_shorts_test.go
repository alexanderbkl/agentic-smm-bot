package application

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"sync"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

func TestResolveShortsSpec(t *testing.T) {
	tests := []struct {
		name          string
		opts          domain.VideoShortsOptions
		duration      float64
		target, least int
		minLen        float64
		whole         bool
	}{
		{"auto five minutes", domain.VideoShortsOptions{}, 300, 4, 3, 18, false},
		{"auto one minute", domain.VideoShortsOptions{Length: "auto"}, 60, 1, 1, 18, false},
		{"explicit count is exact", domain.VideoShortsOptions{Length: "30s_1m", Count: 5}, 600, 5, 5, 30, false},
		{"count capped by what fits", domain.VideoShortsOptions{Length: "1m_2m", Count: 5}, 300, 4, 4, 62, false},
		{"video shorter than the range", domain.VideoShortsOptions{Length: "1m_2m", Count: 3}, 40, 1, 1, 40, true},
		{"invalid options fall back to auto", domain.VideoShortsOptions{Length: "forever", Count: 9}, 300, 4, 3, 18, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := resolveShortsSpec(tt.opts, tt.duration)
			if spec.Target != tt.target || spec.Minimum != tt.least || spec.MinLen != tt.minLen || spec.Whole != tt.whole {
				t.Fatalf("spec = %+v, want target %d minimum %d minLen %v whole %v", spec, tt.target, tt.least, tt.minLen, tt.whole)
			}
			if !spec.Whole && spec.MaxLen+shortPadBefore+shortPadAfter > 60 && tt.opts.Length == "30s_1m" {
				t.Fatalf("padded 30s_1m shorts could exceed one minute: %+v", spec)
			}
		})
	}
}

// fightActivity is a 5-minute video: quiet walk-in, a burst of action at
// 200-230s with a shot cut at 199s, then quiet again.
func fightActivity() *ports.VideoActivity {
	activity := &ports.VideoActivity{Step: 1, Cuts: []float64{199}}
	for i := 0; i < 300; i++ {
		motion, audio := 1.0+float64(i%3)*0.1, -40.0
		if i >= 200 && i < 230 {
			motion, audio = 20, -12
		}
		activity.Motion = append(activity.Motion, motion)
		activity.Audio = append(activity.Audio, audio)
	}
	return activity
}

func TestActionMomentsFindPeakActionAndDoNotOverlap(t *testing.T) {
	activity := fightActivity()
	spec := resolveShortsSpec(domain.VideoShortsOptions{}, 300)
	curve := excitementCurve(activity)
	moments := actionMoments(curve, 1, spec.activityLengths(false), spec, 300, activity.Cuts, 5)
	if len(moments) == 0 {
		t.Fatal("no action moments")
	}
	best := moments[0]
	if best.Start > 205 || best.End < 225 {
		t.Fatalf("best moment %v-%v misses the 200-230s action", best.Start, best.End)
	}
	if best.Start != 199 {
		t.Fatalf("best moment should snap to the 199s cut, starts at %v", best.Start)
	}
	for i, a := range moments {
		if a.End-a.Start < spec.MinLen || a.End-a.Start > spec.MaxLen {
			t.Fatalf("moment %d length %v outside %v-%v", i, a.End-a.Start, spec.MinLen, spec.MaxLen)
		}
		for _, b := range moments[i+1:] {
			if a.Start < b.End && b.Start < a.End {
				t.Fatalf("moments overlap: %+v %+v", a, b)
			}
		}
	}
}

func TestMergeMomentsPrefersActionWhenNarrationIsSparse(t *testing.T) {
	activity := fightActivity()
	curve := excitementCurve(activity)
	transcript := domain.VideoTranscript{
		Segments: []domain.VideoTranscriptSegment{{Start: 2, End: 12, Text: "Welcome to the main event"}},
		Words:    []domain.VideoTranscriptWord{{Start: 2, End: 3, Text: "Welcome"}, {Start: 205, End: 206, Text: "Wow"}},
	}
	speech := []shortMoment{{ShortCandidate: ports.ShortCandidate{Start: 0, End: 25, Text: "Welcome to the main event"}, Speech: 1, Source: "speech"}}
	spec := resolveShortsSpec(domain.VideoShortsOptions{}, 300)
	action := actionMoments(curve, 1, spec.activityLengths(false), spec, 300, activity.Cuts, 5)

	pool := mergeMoments(speech, action, curve, 1, transcript, spec, 300, 10)
	if len(pool) == 0 || pool[0].Source != "action" || pool[0].Start > 205 {
		t.Fatalf("expected the action burst first, got %+v", pool)
	}
	if pool[0].Text != "Wow" {
		t.Fatalf("action moments should carry the words spoken inside them, got %q", pool[0].Text)
	}
}

func TestFitWindowGrowsShortSpeechWindowsInsideTheVideo(t *testing.T) {
	spec := shortsSpec{MinLen: 62, MaxLen: 119}
	start, end := fitWindow(10, 40, spec, 300)
	if end-start < 62 || start < 0 {
		t.Fatalf("fitWindow(10,40) = %v-%v", start, end)
	}
	start, end = fitWindow(270, 295, spec, 300)
	if end > 300 || end-start < 62 {
		t.Fatalf("window near the end = %v-%v", start, end)
	}
	start, end = fitWindow(0, 150, spec, 300)
	if end-start > 119 {
		t.Fatalf("long window not trimmed: %v-%v", start, end)
	}
}

func testMoments() []shortMoment {
	return []shortMoment{
		{ShortCandidate: ports.ShortCandidate{Start: 0, End: 30, Score: 0.2, Text: "first"}},
		{ShortCandidate: ports.ShortCandidate{Start: 40, End: 70, Score: 0.9, Text: "second"}},
		{ShortCandidate: ports.ShortCandidate{Start: 80, End: 110, Score: 0.5}},
		{ShortCandidate: ports.ShortCandidate{Start: 120, End: 150, Score: 0.8}},
	}
}

func TestRankShortsFallbackOrdersByScoreUpToTarget(t *testing.T) {
	studio := &VideoStudio{llm: &videoStudioLLM{err: errors.New("no llm")}}
	plans := studio.rankShorts(context.Background(), &domain.VideoProject{Title: "Talk"}, testMoments(), nil, shortsSpec{Target: 3, Minimum: 2})
	if len(plans) != 3 {
		t.Fatalf("got %d plans, want 3", len(plans))
	}
	for i, want := range []float64{0.9, 0.8, 0.5} {
		if plans[i].candidate.Score != want {
			t.Fatalf("plan %d score = %v, want %v", i, plans[i].candidate.Score, want)
		}
	}
}

func TestRankShortsUsesVisionPicksAndFillsExplicitCount(t *testing.T) {
	vision := &videoStudioLLM{reply: `{"shorts":[
		{"index":4,"title":"Great clip","hook":"Watch this","reason":"Payoff","overlay":{"en":"The comeback nobody expected","es":"La remontada","xx":"ignored"}},
		{"index":4,"title":"Duplicate"},
		{"index":99,"title":"Nope"}]}`}
	main := &videoStudioLLM{err: errors.New("main model must not be called")}
	studio := &VideoStudio{llm: main, vision: vision}
	sheets := [][]byte{[]byte("a"), nil, []byte("c"), []byte("d")}

	plans := studio.rankShorts(context.Background(), &domain.VideoProject{Title: "Fight", Language: "en"}, testMoments(), sheets, shortsSpec{Target: 3, Minimum: 3, Explicit: true})
	if len(main.calls) != 0 || len(vision.calls) != 1 {
		t.Fatalf("vision calls %d, main calls %d", len(vision.calls), len(main.calls))
	}
	call := vision.calls[0]
	if len(call.Images) != 3 || !strings.Contains(call.UserPrompt, "Return exactly 3 shorts") {
		t.Fatalf("unexpected request: %d images, prompt %q", len(call.Images), call.UserPrompt)
	}
	if len(plans) != 3 {
		t.Fatalf("explicit count should be filled to 3, got %d", len(plans))
	}
	first := plans[0]
	if first.candidate.Start != 120 || first.title != "Great clip" || first.overlay["en"] != "The comeback nobody expected" || first.overlay["es"] != "La remontada" {
		t.Fatalf("unexpected first plan: %+v", first)
	}
	if _, ok := first.overlay["xx"]; ok {
		t.Fatal("unknown overlay languages must be dropped")
	}
	if plans[1].candidate.Start != 40 || plans[2].candidate.Start != 80 {
		t.Fatalf("fill should follow local score: %+v", plans[1:])
	}
}

func TestRankShortsFallsBackToMainLLMWhenVisionFails(t *testing.T) {
	vision := &videoStudioLLM{err: errors.New("quota")}
	main := &videoStudioLLM{reply: `{"shorts":[{"index":1,"title":"Only one"}]}`}
	studio := &VideoStudio{llm: main, vision: vision}

	plans := studio.rankShorts(context.Background(), &domain.VideoProject{Title: "Talk"}, testMoments(), nil, shortsSpec{Target: 4, Minimum: 2})
	if len(vision.calls) != 1 || len(main.calls) != 1 {
		t.Fatalf("vision calls %d, main calls %d", len(vision.calls), len(main.calls))
	}
	if len(plans) != 2 || plans[0].title != "Only one" {
		t.Fatalf("auto mode should keep the model pick and fill to the minimum: %+v", plans)
	}
}

// burstActivity is a quiet video with one loud, busy stretch.
func burstActivity(duration, from, to int) *ports.VideoActivity {
	activity := &ports.VideoActivity{Step: 1}
	for i := 0; i < duration; i++ {
		motion, audio := 1.0+float64(i%5)*0.2, -40.0+float64(i%7)
		if i >= from && i < to {
			motion, audio = 25, -10
		}
		activity.Motion = append(activity.Motion, motion)
		activity.Audio = append(activity.Audio, audio)
	}
	return activity
}

// actionPool mirrors shortMoments for a video without narration.
func actionPool(activity *ports.VideoActivity, duration float64, opts domain.VideoShortsOptions) (shortsSpec, []shortMoment) {
	spec := resolveShortsSpec(opts, duration)
	explicit := opts.Normalized().Length != domain.ShortsLengthAuto
	var curve []float64
	var cuts []float64
	if activity != nil {
		curve, cuts = excitementCurve(activity), activity.Cuts
	}
	action := actionMoments(curve, 1, spec.activityLengths(explicit), spec, duration, cuts, maxShortCandidates)
	pool := mergeMoments(nil, action, curve, 1, domain.VideoTranscript{}, spec, duration, maxShortCandidates)
	return spec, fillGaps(pool, spec, spec.activityLengths(explicit)[0], curve, 1, domain.VideoTranscript{}, duration)
}

func TestShortsPoolMeetsRequestedCount(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	tests := []struct {
		name     string
		activity *ports.VideoActivity
		duration float64
		opts     domain.VideoShortsOptions
	}{
		{"1-2 min x3 with an early burst", burstActivity(300, 90, 110), 300, domain.VideoShortsOptions{Length: domain.ShortsLength1mTo2m, Count: 3}},
		{"2-3 min x3 barely fits", burstActivity(400, 150, 170), 400, domain.VideoShortsOptions{Length: domain.ShortsLength2mTo3m, Count: 3}},
		{"fight 1-2 min x4", fightActivity(), 300, domain.VideoShortsOptions{Length: domain.ShortsLength1mTo2m, Count: 4}},
		{"no activity 30s-1m x5", nil, 300, domain.VideoShortsOptions{Length: domain.ShortsLength30sTo1m, Count: 5}},
	}
	for i := 0; i < 20; i++ {
		duration := 300 + rng.Intn(400)
		from := rng.Intn(duration - 30)
		tests = append(tests, struct {
			name     string
			activity *ports.VideoActivity
			duration float64
			opts     domain.VideoShortsOptions
		}{fmt.Sprintf("random %d", i), burstActivity(duration, from, from+10+rng.Intn(20)), float64(duration), domain.VideoShortsOptions{Length: domain.ShortsLengths[1+rng.Intn(4)], Count: 1 + rng.Intn(5)}})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec, pool := actionPool(tt.activity, tt.duration, tt.opts)
			if len(pool) < spec.Target {
				t.Fatalf("pool has %d windows, want at least %d (spec %+v): %+v", len(pool), spec.Target, spec, pool)
			}
			for i, m := range pool {
				if m.Start < 0 || m.End > tt.duration+1e-9 || m.End-m.Start < spec.MinLen-1e-9 || m.End-m.Start > spec.MaxLen+1e-9 {
					t.Fatalf("window %d %.2f-%.2f outside bounds %+v", i, m.Start, m.End, spec)
				}
				if overlapsAny(pool[:i], m.Start, m.End) {
					t.Fatalf("window %d overlaps: %+v", i, pool)
				}
			}
		})
	}
}

func TestFillGapsSpreadsWindowsWithoutActivity(t *testing.T) {
	spec := resolveShortsSpec(domain.VideoShortsOptions{Length: domain.ShortsLength30sTo1m, Count: 2}, 300)
	pool := fillGaps(nil, spec, spec.MinLen, nil, 1, domain.VideoTranscript{}, 300)
	if len(pool) != 2 {
		t.Fatalf("got %d windows, want 2", len(pool))
	}
	if pool[0].Start < 60 {
		t.Fatalf("first window should not hug the opening without activity data: %+v", pool[0])
	}
}

// shortsProcessor records renders for the buildShorts test.
type shortsProcessor struct {
	fakeVideoProcessor
	mu      sync.Mutex
	clips   []ports.VideoClipRequest
	sheets  []ports.ContactSheetRequest
	planned ports.ShortPlanRequest
}

func (p *shortsProcessor) Activity(context.Context, string) (*ports.VideoActivity, error) {
	return fightActivity(), nil
}

func (p *shortsProcessor) PlanShorts(_ context.Context, req ports.ShortPlanRequest) ([]ports.ShortCandidate, error) {
	p.planned = req
	return []ports.ShortCandidate{{Start: 2, End: 12, Text: "Welcome", Score: 2}}, nil
}

func (p *shortsProcessor) ContactSheet(_ context.Context, req ports.ContactSheetRequest) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sheets = append(p.sheets, req)
	return nil
}

func (p *shortsProcessor) RenderClip(_ context.Context, req ports.VideoClipRequest) error {
	p.clips = append(p.clips, req)
	return nil
}

func TestBuildShortsHonoursOptionsAndBurnsOverlayTitle(t *testing.T) {
	processor := &shortsProcessor{}
	llm := &videoStudioLLM{reply: `{"shorts":[{"index":1,"title":"Knockout","overlay":{"en":"Knockout in round one","es":"Nocaut en el primer asalto"}}]}`}
	studio := &VideoStudio{processor: processor, llm: llm}
	project := &domain.VideoProject{
		ID: 7, Title: "Fight", Language: "en", SourcePath: "/tmp/src.mp4", DurationSeconds: 300,
		ShortsOptions: domain.VideoShortsOptions{Length: domain.ShortsLength1mTo2m, Count: 2},
		Transcript: domain.VideoTranscript{
			Segments: []domain.VideoTranscriptSegment{{Start: 2, End: 12, Text: "Welcome"}},
			Words:    []domain.VideoTranscriptWord{{Start: 2, End: 12, Text: "Welcome"}},
		},
	}

	shorts := studio.buildShorts(context.Background(), project, "/tmp/words.json", t.TempDir(), 300)
	if processor.planned.MinDuration != 62 || processor.planned.MaxDuration != 119 {
		t.Fatalf("plan-shorts bounds = %+v", processor.planned)
	}
	if len(processor.sheets) == 0 || processor.sheets[0].End <= processor.sheets[0].Start {
		t.Fatalf("expected per-candidate frame grids, got %+v", processor.sheets)
	}
	if len(shorts) != 2 || len(processor.clips) != 2 {
		t.Fatalf("got %d shorts / %d renders, want 2", len(shorts), len(processor.clips))
	}
	for i, clip := range processor.clips {
		if length := clip.End - clip.Start; length < 62 || length > 120 {
			t.Fatalf("clip %d is %.1fs, outside 1-2 min", i, length)
		}
	}
	if processor.clips[0].Title != "Knockout in round one" || processor.clips[0].TitleSeconds <= 0 {
		t.Fatalf("overlay title not passed to render: %+v", processor.clips[0])
	}
	if shorts[0].OverlayTitleFor("es") != "Nocaut en el primer asalto" || shorts[0].OverlayTitleFor("ru") != "Knockout in round one" {
		t.Fatalf("unexpected overlay titles: %+v", shorts[0])
	}
	if processor.clips[1].Title != "" {
		t.Fatalf("filled short without a model title should have no overlay, got %q", processor.clips[1].Title)
	}
	if math.Abs(shorts[0].Start-processor.clips[0].Start) > 1e-9 {
		t.Fatal("stored short bounds must match the rendered clip")
	}
}
