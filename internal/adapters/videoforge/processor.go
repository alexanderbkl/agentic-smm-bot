// Package videoforge adapts the vendored, CPU-only tools/videoforge/vf
// pipeline (ffmpeg + whisper.cpp) to ports.VideoProcessor. Every call shells
// out to the Python script with a context so a cancelled River job kills the
// child process instead of leaving an orphaned ffmpeg/whisper run behind.
package videoforge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// Config holds the external tool locations. Empty paths fall back to the
// defaults used by the vf script itself.
type Config struct {
	// ScriptPath is the vf executable (default "tools/videoforge/vf"
	// relative to the process working directory).
	ScriptPath string
	// PythonBinary defaults to "python3".
	PythonBinary string
	WhisperCLI   string
	ModelsDir    string
	ENModel      string
	MultiModel   string
	FontsDir     string
	// Threads caps whisper.cpp CPU usage so a render does not starve the
	// web API on a small host. Empty leaves whisper's own default.
	Threads string
	// WorkRoot is where per-call scratch directories are created; empty
	// uses the OS temp dir.
	WorkRoot string
}

// Processor implements ports.VideoProcessor.
type Processor struct {
	cfg Config
}

func New(cfg Config) *Processor {
	if cfg.ScriptPath == "" {
		cfg.ScriptPath = "tools/videoforge/vf"
	}
	if cfg.PythonBinary == "" {
		cfg.PythonBinary = "python3"
	}
	return &Processor{cfg: cfg}
}

func (p *Processor) env() []string {
	// Drop inherited tool settings before appending our own: systemd commonly
	// exports empty WHISPER_*/VIDEOFORGE_* values for optional keys, and an
	// empty WHISPER_EN_MODEL would otherwise reach vf as Path("").
	env := make([]string, 0, len(os.Environ())+6)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "WHISPER_") || strings.HasPrefix(entry, "VIDEOFORGE_") {
			continue
		}
		env = append(env, entry)
	}
	if p.cfg.WhisperCLI != "" {
		env = append(env, "WHISPER_CLI_PATH="+p.cfg.WhisperCLI)
	}
	if p.cfg.ModelsDir != "" {
		env = append(env, "WHISPER_MODELS_DIR="+p.cfg.ModelsDir)
	}
	if p.cfg.ENModel != "" {
		env = append(env, "WHISPER_EN_MODEL="+p.cfg.ENModel)
	}
	if p.cfg.MultiModel != "" {
		env = append(env, "WHISPER_MULTI_MODEL="+p.cfg.MultiModel)
	}
	if p.cfg.FontsDir != "" {
		env = append(env, "VIDEOFORGE_FONTS_DIR="+p.cfg.FontsDir)
	}
	if p.cfg.Threads != "" {
		env = append(env, "WHISPER_THREADS="+p.cfg.Threads)
	}
	return env
}

// run executes vf with args and returns stdout. stderr is included in the
// error so River logs point at the failing ffmpeg/whisper command.
func (p *Processor) run(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, p.cfg.PythonBinary, append([]string{p.cfg.ScriptPath}, args...)...)
	cmd.Env = p.env()
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("videoforge %s: %w: %s", strings.Join(args, " "), err, tail(stderr.String(), 1200))
	}
	return []byte(stdout.String()), nil
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

func (p *Processor) tempDir(pattern string) (string, error) {
	root := p.cfg.WorkRoot
	if root != "" {
		if err := os.MkdirAll(root, 0o755); err != nil {
			return "", fmt.Errorf("create videoforge work root: %w", err)
		}
	}
	dir, err := os.MkdirTemp(root, pattern)
	if err != nil {
		return "", fmt.Errorf("create videoforge temp dir: %w", err)
	}
	return dir, nil
}

func (p *Processor) Probe(ctx context.Context, path string) (*ports.VideoInfo, error) {
	out, err := p.run(ctx, "probe", path)
	if err != nil {
		return nil, err
	}
	var info ports.VideoInfo
	if err := json.Unmarshal(out, &info); err != nil {
		return nil, fmt.Errorf("decode videoforge probe: %w", err)
	}
	return &info, nil
}

func (p *Processor) DetectLanguage(ctx context.Context, path, workdir string) (string, error) {
	out, err := p.run(ctx, "detect-language", path, "--sample", "90")
	if err != nil {
		return "", err
	}
	var result struct {
		Language string `json:"language"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return "", fmt.Errorf("decode videoforge language: %w", err)
	}
	// "auto" means the detector could not decide; whisper.cpp then detects
	// per window during transcription, which is better than guessing a
	// language and picking a model that cannot represent it.
	switch result.Language {
	case "", "auto":
		return "auto", nil
	}
	return result.Language, nil
}

func (p *Processor) Transcribe(ctx context.Context, path, language, workdir string, onProgress func(percent int)) (*domain.VideoTranscript, error) {
	if workdir == "" {
		dir, err := p.tempDir("vf-asr-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		workdir = dir
	}
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		return nil, fmt.Errorf("create transcript workdir: %w", err)
	}
	lang := strings.TrimSpace(language)
	if lang == "" {
		lang = "auto"
	}
	model := p.cfg.MultiModel
	if lang == "en" {
		model = p.cfg.ENModel
	}
	// Anything that is not English needs a multilingual model; an .en model
	// fed other languages hallucinates rather than failing.
	args := []string{"transcribe", path, "--lang", lang, "-o", filepath.Join(workdir, "transcript")}
	if model != "" {
		args = append(args, "--model", model)
	}
	if onProgress == nil {
		if _, err := p.run(ctx, args...); err != nil {
			return nil, err
		}
	} else if _, err := p.runWithProgress(ctx, onProgress, args...); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "transcript.json"))
	if err != nil {
		return nil, fmt.Errorf("read videoforge transcript: %w", err)
	}
	var parsed struct {
		Words    []domain.VideoTranscriptWord    `json:"words"`
		Segments []domain.VideoTranscriptSegment `json:"segments"`
		Language string                          `json:"language"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode videoforge transcript: %w", err)
	}
	return &domain.VideoTranscript{Words: parsed.Words, Segments: parsed.Segments, Language: parsed.Language}, nil
}

// runWithProgress executes vf and parses whisper.cpp progress lines
// ("progress =  42%") out of stderr, invoking onProgress with each one.
// Whisper reports at most once per decoded window, so the value is throttled
// to whole percent changes to avoid pointless database writes.
func (p *Processor) runWithProgress(ctx context.Context, onProgress func(int), args ...string) ([]byte, error) {
	full := append([]string{p.cfg.ScriptPath}, args...)
	cmd := exec.CommandContext(ctx, p.cfg.PythonBinary, full...)
	cmd.Env = p.env()

	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	last := -1
	scanner := bufio.NewScanner(stderr)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var tail bytes.Buffer
	for scanner.Scan() {
		line := scanner.Text()
		// Keep the tail so a failure can report what vf said.
		tail.WriteString(line + "\n")
		if tail.Len() > 8192 {
			tail.Reset()
		}
		if m := progressRe.FindStringSubmatch(line); m != nil {
			if percent, err := strconv.Atoi(m[1]); err == nil && percent != last {
				last = percent
				onProgress(percent)
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		message := strings.TrimSpace(tail.String())
		if message == "" {
			message = err.Error()
		}
		return nil, fmt.Errorf("vf %s: %w: %s", strings.Join(args, " "), err, message)
	}
	return stdout.Bytes(), nil
}

var progressRe = regexp.MustCompile(`progress\s*=\s*(\d+)%`)

func (p *Processor) WriteWordJSON(words []domain.VideoTranscriptWord, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create words dir: %w", err)
	}
	payload, err := json.Marshal(map[string]any{"words": words})
	if err != nil {
		return fmt.Errorf("marshal words: %w", err)
	}
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		return fmt.Errorf("write words json: %w", err)
	}
	return nil
}

func (p *Processor) Poster(ctx context.Context, path, output string) error {
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return err
	}
	_, err := p.run(ctx, "poster", path, "-o", output)
	return err
}

func (p *Processor) ContactSheet(ctx context.Context, req ports.ContactSheetRequest) error {
	if err := os.MkdirAll(filepath.Dir(req.OutputPath), 0o755); err != nil {
		return err
	}
	args := []string{"contact-sheet", req.SourcePath, "-o", req.OutputPath,
		"--frames", strconv.Itoa(positiveOr(req.Frames, 9)),
		"--cols", strconv.Itoa(positiveOr(req.Columns, 3)),
		"--cell", strconv.Itoa(positiveOr(req.CellWidth, 480)),
	}
	if req.End > req.Start {
		args = append(args,
			"--start", fmt.Sprintf("%.3f", req.Start),
			"--end", fmt.Sprintf("%.3f", req.End))
	}
	_, err := p.run(ctx, args...)
	return err
}

func (p *Processor) PlanShorts(ctx context.Context, req ports.ShortPlanRequest) ([]ports.ShortCandidate, error) {
	args := []string{"plan-shorts", "--words", req.WordsPath, "--n", strconv.Itoa(positiveOr(req.Limit, 12))}
	if req.MinDuration > 0 && req.MaxDuration > req.MinDuration {
		args = append(args,
			"--min-dur", fmt.Sprintf("%.1f", req.MinDuration),
			"--max-dur", fmt.Sprintf("%.1f", req.MaxDuration))
	}
	out, err := p.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Candidates []ports.ShortCandidate `json:"candidates"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil, fmt.Errorf("decode videoforge shorts plan: %w", err)
	}
	return parsed.Candidates, nil
}

func (p *Processor) Activity(ctx context.Context, path string) (*ports.VideoActivity, error) {
	out, err := p.run(ctx, "activity", path)
	if err != nil {
		return nil, err
	}
	var activity ports.VideoActivity
	if err := json.Unmarshal(out, &activity); err != nil {
		return nil, fmt.Errorf("decode videoforge activity: %w", err)
	}
	if activity.Step <= 0 {
		activity.Step = 1
	}
	return &activity, nil
}

func positiveOr(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

// titleArgs passes a summary title overlay to vf clip/burn-srt.
func titleArgs(title string, seconds float64) []string {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil
	}
	args := []string{"--title", title}
	if seconds > 0 {
		args = append(args, "--title-seconds", fmt.Sprintf("%.2f", seconds))
	}
	return args
}

func (p *Processor) RenderClip(ctx context.Context, req ports.VideoClipRequest) error {
	if err := os.MkdirAll(filepath.Dir(req.OutputPath), 0o755); err != nil {
		return err
	}
	args := []string{"clip", req.SourcePath,
		"--start", fmt.Sprintf("%.3f", req.Start),
		"--end", fmt.Sprintf("%.3f", req.End),
		"-o", req.OutputPath,
		"--style", orDefault(req.Style, "karaoke"),
	}
	if req.Vertical {
		args = append(args, "--vertical")
	}
	if req.Captions {
		args = append(args, "--captions")
		if req.WordsPath != "" {
			args = append(args, "--asr", req.WordsPath)
		}
	}
	if req.Upper && (req.Captions || strings.TrimSpace(req.Title) != "") {
		args = append(args, "--upper")
	}
	args = append(args, titleArgs(req.Title, req.TitleSeconds)...)
	_, err := p.run(ctx, args...)
	return err
}

func (p *Processor) MuxSubtitles(ctx context.Context, source string, tracks []ports.SubtitleTrack, output string) error {
	if len(tracks) == 0 {
		return fmt.Errorf("no subtitle tracks")
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return err
	}
	args := []string{"mux-subs", source, "-o", output}
	for _, track := range tracks {
		args = append(args, "--sub", track.Language+"="+track.Path)
	}
	_, err := p.run(ctx, args...)
	return err
}

func (p *Processor) BurnSRT(ctx context.Context, req ports.VideoSRTRequest) error {
	if err := os.MkdirAll(filepath.Dir(req.OutputPath), 0o755); err != nil {
		return err
	}
	args := []string{"burn-srt", req.SourcePath,
		"--srt", req.SRTPath,
		"--start", fmt.Sprintf("%.3f", req.Start),
		"--end", fmt.Sprintf("%.3f", req.End),
		"-o", req.OutputPath,
		"--style", orDefault(req.Style, "boxed"),
	}
	if req.Vertical {
		args = append(args, "--vertical")
	}
	args = append(args, titleArgs(req.Title, req.TitleSeconds)...)
	_, err := p.run(ctx, args...)
	return err
}

func orDefault(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
