package ports

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// VideoInfo is the subset of ffprobe metadata the Video Studio needs.
type VideoInfo struct {
	Duration float64 `json:"duration"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	FPS      float64 `json:"fps"`
	HasAudio bool    `json:"has_audio"`
	SizeMB   float64 `json:"size_mb"`
}

// ShortCandidate is one locally-scored candidate window returned by the
// processor before the LLM ranks/narrates it.
type ShortCandidate struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
	Score float64 `json:"score"`
}

// SubtitleTrack is one subtitle file to mux into a container.
type SubtitleTrack struct {
	Language string
	Label    string
	Path     string
}

// VideoProcessor is the hexagonal port for the CPU-only rendering pipeline
// (ffmpeg + whisper.cpp, vendored in tools/videoforge). Implementations may
// shell out to external binaries; callers must only invoke long methods from
// background jobs, never from an HTTP request.
type VideoProcessor interface {
	// Probe reads duration/dimensions/audio presence.
	Probe(ctx context.Context, path string) (*VideoInfo, error)
	// DetectLanguage runs a short ASR pass and returns the detected ISO
	// language code (e.g. "en", "es").
	DetectLanguage(ctx context.Context, path, workdir string) (string, error)
	// Transcribe transcribes the whole file in language (empty/"auto"
	// lets whisper detect it) and returns timed words and segments.
	//
	// onProgress, when non-nil, is called with 0-100 while the ASR pass
	// runs. A 20-minute video spends most of its processing time here, so
	// without it the UI sits on one number for many minutes.
	Transcribe(ctx context.Context, path, language, workdir string, onProgress func(percent int)) (*domain.VideoTranscript, error)
	// WriteWordJSON persists the words in the shape vf clip/captions
	// expects, so several renders can reuse one ASR pass.
	WriteWordJSON(words []domain.VideoTranscriptWord, path string) error
	// Poster extracts one representative frame as a JPEG.
	Poster(ctx context.Context, path, output string) error
	// ContactSheet tiles frames spread across the video into one image,
	// used for LLM vision analysis.
	ContactSheet(ctx context.Context, path, output string, frames int) error
	// PlanShorts scores locally coherent speech windows and returns up to
	// limit non-overlapping candidates (start/end/text/score), which the
	// LLM then ranks and narrates.
	PlanShorts(ctx context.Context, wordsPath string, limit int, workdir string) ([]ShortCandidate, error)
	// RenderClip renders a (optionally vertical, captioned) excerpt. When
	// captions is true the source-language ASS track is burned in using
	// the words file at wordsPath.
	RenderClip(ctx context.Context, req VideoClipRequest) error
	// MuxSubtitles copies the source video stream and adds mov_text
	// subtitle tracks (one per language) to output.
	MuxSubtitles(ctx context.Context, source string, tracks []SubtitleTrack, output string) error
	// BurnSRT renders an excerpt with a specific (typically translated)
	// SRT track burned in, used for on-demand per-language short variants
	// where word-level timing for the translated text is unavailable.
	BurnSRT(ctx context.Context, req VideoSRTRequest) error
}

// VideoSRTRequest describes one translated-caption excerpt render.
type VideoSRTRequest struct {
	SourcePath string
	SRTPath    string
	OutputPath string
	Start      float64
	End        float64
	Vertical   bool
	Style      string
}

// VideoClipRequest describes one excerpt render.
type VideoClipRequest struct {
	SourcePath string
	OutputPath string
	Start      float64
	End        float64
	Vertical   bool
	Captions   bool
	WordsPath  string
	// Upper uppercases burned captions (TikTok/Reels style).
	Upper bool
	// Style is karaoke (default), boxed or minimal.
	Style string
}
