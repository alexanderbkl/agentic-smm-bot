package postgres

import (
	"encoding/json"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/model"
)

func TestMarshalJSONFallsBackToZeroValueForNil(t *testing.T) {
	got, err := marshalJSON[map[string]string](nil, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if got != "{}" {
		t.Fatalf("nil map marshalled to %q, want {}", got)
	}

	got, err = marshalJSON[[]domain.VideoShort](nil, []domain.VideoShort{})
	if err != nil {
		t.Fatal(err)
	}
	if got != "[]" {
		t.Fatalf("nil slice marshalled to %q, want []", got)
	}
}

func TestToDomainVideoProjectRoundTripsPipelineArtifacts(t *testing.T) {
	shorts := []domain.VideoShort{
		{
			Index:         0,
			Start:         12.5,
			End:           40,
			Title:         "The hook",
			Hook:          "Watch this",
			Reason:        "Self-contained",
			Score:         0.91,
			FilePath:      "/tmp/short.mp4",
			ThumbnailPath: "/tmp/short.jpg",
			Renders:       map[string]string{"es": "/tmp/short.es.mp4"},
		},
	}
	captions := map[string]domain.VideoCaptionFile{
		"en": {Language: "en", SRT: "/tmp/en.srt", VTT: "/tmp/en.vtt"},
		"de": {Language: "de", SRT: "/tmp/de.srt", VTT: "/tmp/de.vtt"},
	}
	translations := map[string][]domain.VideoTranscriptSegment{
		"de": {{Start: 0, End: 2, Text: "Hallo"}},
	}
	clientID := int64(42)

	marshal := func(t *testing.T, value any) string {
		t.Helper()
		b, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	record := &model.VideoProject{
		ID:              7,
		UserID:          3,
		ClientID:        &clientID,
		Title:           "Episode",
		SourceFilename:  "episode.mp4",
		SourcePath:      "/tmp/episode.mp4",
		SourceSizeBytes: 1024,
		DurationSeconds: 600,
		Width:           1920,
		Height:          1080,
		Status:          domain.VideoProjectStatusReady,
		Language:        "en",
		Transcript:      marshal(t, domain.VideoTranscript{Segments: []domain.VideoTranscriptSegment{{Start: 0, End: 2, Text: "Hi"}}}),
		Translations:    marshal(t, translations),
		Captions:        marshal(t, captions),
		Analysis:        marshal(t, domain.VideoAnalysis{Title: "Episode", Summary: "Talk", Tags: []string{"a"}}),
		Shorts:          marshal(t, shorts),
		Assets:          marshal(t, domain.VideoProjectAssets{Poster: "/tmp/poster.jpg", Subtitled: "/tmp/full.mp4"}),
		Metadata:        marshal(t, map[string]any{"translation_errors": map[string]string{"ru": "failed"}}),
	}

	project, err := toDomainVideoProject(record)
	if err != nil {
		t.Fatal(err)
	}

	if project.ID != 7 || project.UserID != 3 || project.ClientID == nil || *project.ClientID != 42 {
		t.Fatalf("identity fields lost: %+v", project)
	}
	if project.DurationSeconds != 600 || project.Width != 1920 || project.Height != 1080 {
		t.Fatalf("probe fields lost: %+v", project)
	}
	if len(project.Transcript.Segments) != 1 || project.Transcript.Segments[0].Text != "Hi" {
		t.Fatalf("transcript lost: %+v", project.Transcript)
	}
	if project.Translations["de"][0].Text != "Hallo" {
		t.Fatalf("translations lost: %+v", project.Translations)
	}
	if project.Captions["en"].SRT != "/tmp/en.srt" || len(project.Captions) != 2 {
		t.Fatalf("captions lost: %+v", project.Captions)
	}
	if project.Analysis.Summary != "Talk" {
		t.Fatalf("analysis lost: %+v", project.Analysis)
	}
	if len(project.Shorts) != 1 || project.Shorts[0].Renders["es"] != "/tmp/short.es.mp4" {
		t.Fatalf("shorts/renders lost: %+v", project.Shorts)
	}
	if project.Assets.Subtitled != "/tmp/full.mp4" {
		t.Fatalf("assets lost: %+v", project.Assets)
	}
	if project.Metadata["translation_errors"] == nil {
		t.Fatalf("metadata lost: %+v", project.Metadata)
	}
}

func TestToDomainVideoProjectHandlesEmptyJSONBTags(t *testing.T) {
	// GORM returns the column defaults as `{}`/`[]`, so the mapper must not
	// fail (or panic) on a freshly-created row.
	record := &model.VideoProject{
		ID:           1,
		Status:       domain.VideoProjectStatusUploaded,
		Transcript:   "{}",
		Translations: "{}",
		Captions:     "{}",
		Analysis:     "{}",
		Shorts:       "[]",
		Assets:       "{}",
		Metadata:     "{}",
	}
	project, err := toDomainVideoProject(record)
	if err != nil {
		t.Fatal(err)
	}
	if project.Translations == nil || project.Captions == nil || project.Shorts == nil || project.Metadata == nil {
		t.Fatalf("empty JSONB columns should decode to empty collections: %+v", project)
	}
}

func TestToDomainVideoProjectRejectsInvalidJSON(t *testing.T) {
	record := &model.VideoProject{ID: 1, Captions: "{"}
	if _, err := toDomainVideoProject(record); err == nil {
		t.Fatal("expected invalid captions JSON to fail")
	}
}
