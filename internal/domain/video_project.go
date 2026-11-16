package domain

import (
	"errors"
	"time"
)

// Video project lifecycle. A project is created as soon as the upload is
// accepted (status uploaded), queued for the River video worker (queued),
// then processed (processing) until it either succeeds (ready) or fails
// (failed, with ErrorMessage explaining why).
const (
	VideoProjectStatusUploaded   = "uploaded"
	VideoProjectStatusQueued     = "queued"
	VideoProjectStatusProcessing = "processing"
	VideoProjectStatusReady      = "ready"
	VideoProjectStatusFailed     = "failed"
)

// ErrVideoProjectNotFound is returned when a video project lookup finds no
// matching record (or the record belongs to another user).
var ErrVideoProjectNotFound = errors.New("video project not found")

// VideoTranscriptWord is one timed word emitted by whisper.cpp. Words keep
// their original timing so translated caption tracks can reuse the source
// timeline exactly.
type VideoTranscriptWord struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

// VideoTranscriptSegment is one sentence/phrase with its timing.
type VideoTranscriptSegment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

// VideoTranscript is the full ASR output for a project.
type VideoTranscript struct {
	Segments []VideoTranscriptSegment `json:"segments"`
	Words    []VideoTranscriptWord    `json:"words"`
	// Language is the language whisper actually transcribed in. It differs
	// from the pre-detection guess when detection returns "auto".
	Language string `json:"language,omitempty"`
}

// VideoCaptionFile points at the generated SRT/VTT files for one language.
type VideoCaptionFile struct {
	Language string `json:"language"`
	SRT      string `json:"srt"`
	VTT      string `json:"vtt"`
}

// VideoAnalysis is the LLM's read of the video (from a contact sheet plus a
// transcript excerpt), used to give projects a human title, summary and
// ready-to-post copy.
type VideoAnalysis struct {
	Title    string   `json:"title"`
	Summary  string   `json:"summary"`
	Hook     string   `json:"hook"`
	Tags     []string `json:"tags"`
	Topics   []string `json:"topics"`
	Language string   `json:"language"`
}

// VideoShort is one extracted vertical clip. Renders holds the per-language
// burned-in variants generated on demand (keyed by ISO language code), so
// the UI can offer "download with Spanish captions" without re-rendering
// the whole project.
type VideoShort struct {
	Index         int               `json:"index"`
	Start         float64           `json:"start"`
	End           float64           `json:"end"`
	Title         string            `json:"title"`
	Hook          string            `json:"hook"`
	Reason        string            `json:"reason"`
	Score         float64           `json:"score"`
	FilePath      string            `json:"file_path"`
	ThumbnailPath string            `json:"thumbnail_path"`
	Renders       map[string]string `json:"renders,omitempty"`
}

// VideoProjectAssets holds paths to the derived media files. They are
// absolute paths on disk; the HTTP layer streams them through authenticated
// media routes rather than exposing the filesystem.
type VideoProjectAssets struct {
	Poster       string `json:"poster"`
	ContactSheet string `json:"contact_sheet"`
	// Preview is a short burned-in captioned excerpt (source language)
	// meant for a quick look; PreviewSeconds records its length.
	Preview        string  `json:"preview"`
	PreviewSeconds float64 `json:"preview_seconds"`
	// Subtitled is the full-length MP4 with one selectable subtitle track
	// per language (en/es/ru/de).
	Subtitled string `json:"subtitled"`
}

// VideoProject is a processed (or in-flight) long-form video.
type VideoProject struct {
	ID       int64
	UserID   int64
	ClientID *int64
	Title    string
	// SourceFilename is the original upload name; SourcePath is the
	// absolute path of the stored upload.
	SourceFilename  string
	SourcePath      string
	SourceSizeBytes int64
	DurationSeconds float64
	Width           int
	Height          int
	Status          string
	// Language is the ASR-detected language of the source audio.
	Language     string
	ErrorMessage string

	Transcript VideoTranscript
	// Translations maps each caption language (en/es/ru/de) to its timed
	// segments. The source language usually maps to the original
	// transcript.
	Translations map[string][]VideoTranscriptSegment
	Captions     map[string]VideoCaptionFile
	Analysis     VideoAnalysis
	Shorts       []VideoShort
	Assets       VideoProjectAssets
	Metadata     map[string]any

	CreatedAt time.Time
	UpdatedAt time.Time
}

// CaptionLanguages is the fixed set of subtitle languages the Video Studio
// produces for every project, in display order.
var CaptionLanguages = []string{"en", "es", "ru", "de"}

// CaptionLanguageLabel returns the native name of a caption language.
func CaptionLanguageLabel(code string) string {
	switch code {
	case "en":
		return "English"
	case "es":
		return "Español"
	case "ru":
		return "Русский"
	case "de":
		return "Deutsch"
	default:
		return code
	}
}
