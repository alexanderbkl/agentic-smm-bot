package application

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// videoStudioLLM stubs only the generic video task used by the pipeline.
// The embedded nil interface satisfies the rest of ports.LLMProvider.
type videoStudioLLM struct {
	ports.LLMProvider
	reply string
	err   error
	calls []ports.VideoTaskRequest
}

func (f *videoStudioLLM) RunVideoTask(_ context.Context, req ports.VideoTaskRequest) (*ports.VideoTaskResponse, error) {
	f.calls = append(f.calls, req)
	if f.err != nil {
		return nil, f.err
	}
	return &ports.VideoTaskResponse{Text: f.reply}, nil
}

func TestFormatSRTAndVTT(t *testing.T) {
	segments := []domain.VideoTranscriptSegment{
		{Start: 0, End: 1.234, Text: "  Hello world  "},
		{Start: 3661.5, End: 3662, Text: ""},
		{Start: 2.5, End: 3, Text: "Second line"},
	}

	srt := formatSRT(segments)
	wantSRT := "1\n00:00:00,000 --> 00:00:01,234\nHello world\n\n2\n00:00:02,500 --> 00:00:03,000\nSecond line\n\n"
	if srt != wantSRT {
		t.Fatalf("formatSRT mismatch:\n got: %q\nwant: %q", srt, wantSRT)
	}

	vtt := formatVTT(segments)
	wantVTT := "WEBVTT\n\n00:00:00.000 --> 00:00:01.234\nHello world\n\n00:00:02.500 --> 00:00:03.000\nSecond line\n\n"
	if vtt != wantVTT {
		t.Fatalf("formatVTT mismatch:\n got: %q\nwant: %q", vtt, wantVTT)
	}

	if got := srtTimestamp(-5); got != "00:00:00,000" {
		t.Fatalf("negative timestamp = %q, want zero", got)
	}
	if got := srtTimestamp(3723.9996); got != "01:02:04,000" {
		t.Fatalf("rounded timestamp = %q, want 01:02:04,000", got)
	}
}

func TestBuildCaptionTracksTranslatesAndFallsBack(t *testing.T) {
	segments := []domain.VideoTranscriptSegment{
		{Start: 0, End: 2, Text: "Hello there"},
		{Start: 2, End: 4, Text: "Welcome back"},
	}
	dir := t.TempDir()

	t.Run("successful translation", func(t *testing.T) {
		llm := &videoStudioLLM{reply: `{"es":[{"i":0,"text":"Hola"},{"i":1,"text":"Bienvenido"}],"ru":[{"i":0,"text":"Привет"},{"i":1,"text":"С возвращением"}],"de":[{"i":0,"text":"Hallo"},{"i":1,"text":"Willkommen"}]}`}
		studio := &VideoStudio{llm: llm}

		translations, captions, errs := studio.buildCaptionTracks(context.Background(), "en", segments, dir)
		if len(errs) != 0 {
			t.Fatalf("unexpected errors: %v", errs)
		}
		if len(llm.calls) != 1 {
			t.Fatalf("expected one translation call, got %d", len(llm.calls))
		}
		if got := translations["en"][0].Text; got != "Hello there" {
			t.Fatalf("source track changed: %q", got)
		}
		if got := translations["es"][1].Text; got != "Bienvenido" {
			t.Fatalf("translated text = %q", got)
		}
		if translations["es"][0].Start != segments[0].Start || translations["es"][0].End != segments[0].End {
			t.Fatalf("timings were not preserved: %+v", translations["es"][0])
		}
		for _, lang := range domain.CaptionLanguages {
			caption, ok := captions[lang]
			if !ok {
				t.Fatalf("missing caption track %q", lang)
			}
			if data, err := os.ReadFile(caption.SRT); err != nil || !strings.Contains(string(data), "-->") {
				t.Fatalf("caption %s not written: %v", lang, err)
			}
			if data, err := os.ReadFile(caption.VTT); err != nil || !strings.HasPrefix(string(data), "WEBVTT") {
				t.Fatalf("vtt %s not written: %v", lang, err)
			}
		}
	})

	t.Run("llm failure keeps source text", func(t *testing.T) {
		llm := &videoStudioLLM{err: errors.New("provider down")}
		studio := &VideoStudio{llm: llm}

		translations, captions, errs := studio.buildCaptionTracks(context.Background(), "en", segments, t.TempDir())
		for _, lang := range []string{"es", "ru", "de"} {
			if errs[lang] == "" {
				t.Fatalf("expected an error recorded for %s", lang)
			}
			if got := translations[lang][0].Text; got != "Hello there" {
				t.Fatalf("%s fallback text = %q, want source text", lang, got)
			}
			if captions[lang].SRT == "" {
				t.Fatalf("%s should still get a caption file", lang)
			}
		}
	})

	t.Run("invalid json keeps source text", func(t *testing.T) {
		llm := &videoStudioLLM{reply: "<html>not json</html>"}
		studio := &VideoStudio{llm: llm}

		translations, _, errs := studio.buildCaptionTracks(context.Background(), "en", segments, t.TempDir())
		if errs["es"] != "translation returned invalid JSON" {
			t.Fatalf("unexpected error text: %q", errs["es"])
		}
		if translations["es"][0].Text != "Hello there" {
			t.Fatalf("expected source fallback, got %q", translations["es"][0].Text)
		}
	})
}

func TestBuildCaptionTracksMismatchedLineCountFallsBack(t *testing.T) {
	segments := []domain.VideoTranscriptSegment{
		{Start: 0, End: 2, Text: "One"},
		{Start: 2, End: 4, Text: "Two"},
	}
	// Only one Spanish line comes back for two segments; the pipeline keeps
	// the copied source track and records the mismatch.
	llm := &videoStudioLLM{reply: `{"es":[{"i":0,"text":"Uno"}],"ru":[{"i":0,"text":"Один"},{"i":1,"text":"Два"}],"de":[{"i":0,"text":"Eins"},{"i":1,"text":"Zwei"}]}`}
	studio := &VideoStudio{llm: llm}

	translations, _, errs := studio.buildCaptionTracks(context.Background(), "en", segments, t.TempDir())
	if errs["es"] == "" {
		t.Fatal("expected a mismatch error for es")
	}
	if got := translations["es"][1].Text; got != "Two" {
		t.Fatalf("es fallback = %q, want source text", got)
	}
	if got := translations["ru"][1].Text; got != "Два" {
		t.Fatalf("ru translation = %q", got)
	}
}

func TestRankShortsFallbackOrdersByScoreAndCapsFive(t *testing.T) {
	candidates := []ports.ShortCandidate{
		{Start: 0, End: 10, Score: 0.2},
		{Start: 10, End: 20, Score: 0.9},
		{Start: 20, End: 30, Score: 0.5},
		{Start: 30, End: 40, Score: 0.8},
		{Start: 40, End: 50, Score: 0.1},
		{Start: 50, End: 60, Score: 0.7},
	}
	studio := &VideoStudio{llm: &videoStudioLLM{err: errors.New("no llm")}}

	plans := studio.rankShorts(context.Background(), &domain.VideoProject{Title: "Talk"}, candidates)
	if len(plans) != 5 {
		t.Fatalf("got %d plans, want 5", len(plans))
	}
	wantScores := []float64{0.9, 0.8, 0.7, 0.5, 0.2}
	for i, want := range wantScores {
		if plans[i].candidate.Score != want {
			t.Fatalf("plan %d score = %v, want %v", i, plans[i].candidate.Score, want)
		}
	}
}

func TestRankShortsUsesLLMPicksAndIgnoresInvalidIndices(t *testing.T) {
	candidates := []ports.ShortCandidate{
		{Start: 0, End: 10, Score: 0.2, Text: "first"},
		{Start: 10, End: 20, Score: 0.9, Text: "second"},
	}
	llm := &videoStudioLLM{reply: `{"shorts":[{"index":2,"title":"Great clip","hook":"You need to hear this","reason":"Clear payoff"},{"index":1,"title":"Duplicate","hook":"","reason":""},{"index":99,"title":"Nope","hook":"","reason":""}]}`}
	studio := &VideoStudio{llm: llm}

	plans := studio.rankShorts(context.Background(), &domain.VideoProject{Title: "Talk", Language: "en"}, candidates)
	if len(plans) != 2 {
		t.Fatalf("got %d plans, want 2 (out-of-range pick ignored)", len(plans))
	}
	if plans[0].candidate.Start != 10 || plans[0].title != "Great clip" || plans[0].hook != "You need to hear this" {
		t.Fatalf("unexpected first plan: %+v", plans[0])
	}
	if plans[1].candidate.Start != 0 {
		t.Fatalf("second pick should be candidate index 1: %+v", plans[1])
	}
}

func TestEvenlySpacedCandidates(t *testing.T) {
	if got := evenlySpacedCandidates(4, 5); got != nil {
		t.Fatalf("short videos should produce no candidates, got %+v", got)
	}

	got := evenlySpacedCandidates(120, 5)
	if len(got) != 5 {
		t.Fatalf("got %d candidates, want 5", len(got))
	}
	for _, c := range got {
		if c.Start < 0 || c.End > 120 || c.End <= c.Start {
			t.Fatalf("candidate out of bounds: %+v", c)
		}
	}
}

func TestClipTextTruncatesRunes(t *testing.T) {
	if got := clipText("héllo", 10); got != "héllo" {
		t.Fatalf("clipText changed short input: %q", got)
	}
	if got := clipText("héllo world", 5); got != "héllo" {
		t.Fatalf("clipText rune truncation = %q, want héllo", got)
	}
}

func TestCleanListDeduplicatesAndStripsHashes(t *testing.T) {
	got := cleanList([]string{" #Travel ", "travel", "", "Food", "TRAVEL", "Nature"}, 3)
	want := []string{"Travel", "Food", "Nature"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestCaptionLanguageAndHelpers(t *testing.T) {
	for _, lang := range domain.CaptionLanguages {
		if !isCaptionLanguage(lang) {
			t.Fatalf("%q should be a caption language", lang)
		}
	}
	if isCaptionLanguage("fr") || isCaptionLanguage("") {
		t.Fatal("unexpected caption language accepted")
	}

	if got := friendlyVideoError(errors.New("ffmpeg exited 1")); !strings.Contains(got, "ffmpeg") {
		t.Fatalf("friendlyVideoError lost detail: %q", got)
	}
}

func TestFormatVideoStudioDurationAndProgress(t *testing.T) {
	cases := map[float64]string{0: "0:00", 65: "1:05", 3661: "1:01:01"}
	for seconds, want := range cases {
		if got := formatVideoStudioDuration(seconds); got != want {
			t.Fatalf("formatVideoStudioDuration(%v) = %q, want %q", seconds, got, want)
		}
	}

	if got := videoStudioProgress(domain.VideoProject{Status: domain.VideoProjectStatusQueued}); got != 10 {
		t.Fatalf("queued progress = %d", got)
	}
	if got := videoStudioProgress(domain.VideoProject{
		Status:     domain.VideoProjectStatusProcessing,
		Transcript: domain.VideoTranscript{Segments: []domain.VideoTranscriptSegment{{Text: "hi"}}},
	}); got != 55 {
		t.Fatalf("transcribing progress = %d", got)
	}
	if got := videoStudioProgress(domain.VideoProject{Status: domain.VideoProjectStatusReady}); got != 100 {
		t.Fatalf("ready progress = %d", got)
	}
}

func TestLooksLikeVideoDocument(t *testing.T) {
	yes := []struct{ name, mime string }{
		{"clip.mp4", ""},
		{"clip.MOV", ""},
		{"file.bin", "video/webm"},
		{"recording.mkv", ""},
	}
	for _, tc := range yes {
		if !looksLikeVideoDocument(tc.name, tc.mime) {
			t.Fatalf("%q (%s) should be accepted", tc.name, tc.mime)
		}
	}
	no := []struct{ name, mime string }{
		{"notes.txt", "text/plain"},
		{"image.png", "image/png"},
		{"", ""},
	}
	for _, tc := range no {
		if looksLikeVideoDocument(tc.name, tc.mime) {
			t.Fatalf("%q (%s) should be rejected", tc.name, tc.mime)
		}
	}
}

func TestSourceCaptionFilePathsStayInsideProject(t *testing.T) {
	// Sanity check used by the bot when it reads caption files back: every
	// path the pipeline writes must remain inside the project directory.
	dir := t.TempDir()
	studio := &VideoStudio{llm: &videoStudioLLM{reply: `{}`}}
	_, captions, _ := studio.buildCaptionTracks(context.Background(), "en", []domain.VideoTranscriptSegment{{Start: 0, End: 1, Text: "hi"}}, dir)
	for lang, caption := range captions {
		for _, path := range []string{caption.SRT, caption.VTT} {
			rel, err := filepath.Rel(dir, path)
			if err != nil || strings.HasPrefix(rel, "..") {
				t.Fatalf("%s path %q escapes project dir %q", lang, path, dir)
			}
		}
	}
}
