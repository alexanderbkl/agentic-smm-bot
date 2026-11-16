package application

// video_studio_pipeline.go contains the prompt/JSON wiring shared by the
// Video Studio stages: translated caption tracks, vision analysis and short
// ranking. All prompts live here (not in the LLM adapters) so the pipeline
// can evolve without touching four provider integrations.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

type translationLines struct {
	Lines []translationLine `json:"lines"`
}

type translationLine struct {
	Index int    `json:"i"`
	Text  string `json:"text"`
}

// buildCaptionTracks translates the source segments into every caption
// language, writes SRT/VTT files and returns both maps plus per-language
// errors (a failed translation keeps the source text so the user still gets
// a usable subtitle file).
func (v *VideoStudio) buildCaptionTracks(ctx context.Context, sourceLang string, segments []domain.VideoTranscriptSegment, dir string) (map[string][]domain.VideoTranscriptSegment, map[string]domain.VideoCaptionFile, map[string]string) {
	translations := map[string][]domain.VideoTranscriptSegment{}
	captions := map[string]domain.VideoCaptionFile{}
	errorsByLang := map[string]string{}

	targets := make([]string, 0, len(domain.CaptionLanguages))
	for _, lang := range domain.CaptionLanguages {
		if lang == sourceLang {
			translations[lang] = append([]domain.VideoTranscriptSegment(nil), segments...)
		} else {
			targets = append(targets, lang)
		}
	}

	translated := v.translateSegments(ctx, sourceLang, targets, segments, &errorsByLang)
	for lang, translatedSegments := range translated {
		translations[lang] = translatedSegments
	}

	captionsDir := filepath.Join(dir, "captions")
	if err := os.MkdirAll(captionsDir, 0o755); err != nil {
		log.Printf("video studio: create captions dir: %v", err)
	}
	for _, lang := range domain.CaptionLanguages {
		segs := translations[lang]
		srtPath := filepath.Join(captionsDir, lang+".srt")
		vttPath := filepath.Join(captionsDir, lang+".vtt")
		if err := os.WriteFile(srtPath, []byte(formatSRT(segs)), 0o644); err != nil {
			errorsByLang[lang] = "could not write SRT: " + err.Error()
			continue
		}
		if err := os.WriteFile(vttPath, []byte(formatVTT(segs)), 0o644); err != nil {
			errorsByLang[lang] = "could not write VTT: " + err.Error()
			continue
		}
		captions[lang] = domain.VideoCaptionFile{Language: lang, SRT: srtPath, VTT: vttPath}
	}
	return translations, captions, errorsByLang
}

// translateSegments translates a slice of timed segments into targetLangs in
// one JSON round-trip per chunk, preserving indices and timings exactly.
func (v *VideoStudio) translateSegments(ctx context.Context, sourceLang string, targetLangs []string, segments []domain.VideoTranscriptSegment, errorsByLang *map[string]string) map[string][]domain.VideoTranscriptSegment {
	out := map[string][]domain.VideoTranscriptSegment{}
	if len(segments) == 0 || len(targetLangs) == 0 {
		return out
	}

	// Chunk by line count and characters so providers return well-formed
	// JSON instead of truncating long outputs.
	type chunk struct{ start, end int }
	chunks := []chunk{}
	start := 0
	chars := 0
	for i, seg := range segments {
		chars += len(seg.Text)
		if i-start+1 >= 40 || chars >= 3500 {
			chunks = append(chunks, chunk{start, i + 1})
			start = i + 1
			chars = 0
		}
	}
	if start < len(segments) {
		chunks = append(chunks, chunk{start, len(segments)})
	}

	for _, lang := range targetLangs {
		out[lang] = make([]domain.VideoTranscriptSegment, len(segments))
		copy(out[lang], segments)
	}

	for _, c := range chunks {
		lines := make([]translationLine, 0, c.end-c.start)
		for i := c.start; i < c.end; i++ {
			lines = append(lines, translationLine{Index: i, Text: segments[i].Text})
		}
		payload, err := json.Marshal(translationLines{Lines: lines})
		if err != nil {
			continue
		}
		result, err := v.runLLM(ctx, ports.VideoTaskRequest{
			SystemPrompt: translationSystemPrompt(sourceLang, targetLangs),
			UserPrompt:   string(payload),
			JSONMode:     true,
		})
		if err != nil {
			log.Printf("video studio: translate %v: %v", targetLangs, err)
			for _, lang := range targetLangs {
				(*errorsByLang)[lang] = "translation failed: " + err.Error()
			}
			continue
		}
		var decoded map[string][]translationLine
		if err := decodeLLMJSON(result, &decoded); err != nil {
			log.Printf("video studio: decode translations: %v", err)
			for _, lang := range targetLangs {
				(*errorsByLang)[lang] = "translation returned invalid JSON"
			}
			continue
		}
		for _, lang := range targetLangs {
			linesOut := decoded[lang]
			if len(linesOut) != c.end-c.start {
				log.Printf("video studio: translation %s returned %d/%d lines", lang, len(linesOut), c.end-c.start)
				(*errorsByLang)[lang] = "translation returned a mismatched line count"
				continue
			}
			for _, line := range linesOut {
				if line.Index < c.start || line.Index >= c.end {
					continue
				}
				text := strings.TrimSpace(line.Text)
				if text == "" {
					continue
				}
				out[lang][line.Index].Text = text
			}
		}
	}
	return out
}

func translationSystemPrompt(sourceLang string, targetLangs []string) string {
	names := make([]string, 0, len(targetLangs))
	for _, lang := range targetLangs {
		names = append(names, fmt.Sprintf("%q (%s)", lang, domain.CaptionLanguageLabel(lang)))
	}
	return fmt.Sprintf(`You are a professional subtitle translator. Translate each timed subtitle line from %s into: %s.

Rules:
- Keep every line separate and preserve its "i" index exactly (same count, same order).
- Translate naturally and idiomatically for on-screen subtitles; keep meaning, tone and names.
- Do not merge, split, add or drop lines. Do not add explanations or notes.
- Keep numbers, hashtags and URLs unchanged.

Return ONLY valid JSON in this exact shape:
{"en":[{"i":0,"text":"..."}],"es":[...],"ru":[...],"de":[...]}
Only include the requested target languages, but include all of them.`, domain.CaptionLanguageLabel(sourceLang), strings.Join(names, ", "))
}

// analyzeVideo asks the configured LLM (with vision when available) to
// describe the video and produce ready-to-post metadata.
func (v *VideoStudio) analyzeVideo(ctx context.Context, project *domain.VideoProject, contactSheet string, segments []domain.VideoTranscriptSegment) domain.VideoAnalysis {
	fallback := domain.VideoAnalysis{
		Title:    project.Title,
		Summary:  excerptFromSegments(segments, 400),
		Hook:     firstSentence(segments),
		Tags:     []string{},
		Topics:   []string{},
		Language: project.Language,
	}
	if v.llm == nil {
		return fallback
	}

	var images [][]byte
	if contactSheet != "" {
		if data, err := os.ReadFile(contactSheet); err == nil {
			images = append(images, data)
		}
	}
	excerpt := excerptFromSegments(segments, 6000)
	userPrompt := fmt.Sprintf(`Video title: %s
Detected spoken language: %s
Duration: %.1f seconds
Transcript excerpt:
%s

Analyze the video (use the contact-sheet frames when provided) and return ONLY valid JSON:
{
  "title": "short editorial title (max 70 chars)",
  "summary": "2-4 sentence summary of what happens and why it is interesting",
  "hook": "one scroll-stopping opening line (max 120 chars)",
  "tags": ["3-8 short topical tags without #"],
  "topics": ["2-5 broader themes"],
  "language": "ISO code of the language you wrote the title/summary/hook in"
}
Write the title, summary and hook in the video's spoken language (%s) unless it is unclear, in which case use English. Do not invent facts that are not visible or spoken.`,
		project.Title, project.Language, project.DurationSeconds, excerpt, displayLanguage(project.Language))

	result, err := v.runLLM(ctx, ports.VideoTaskRequest{
		SystemPrompt: "You are a senior short-form video editor and social media strategist. You analyze videos from a contact sheet and transcript and return concise, factual metadata as JSON.",
		UserPrompt:   userPrompt,
		Images:       images,
		JSONMode:     true,
	})
	if err != nil {
		log.Printf("video studio: analyze project %d: %v", project.ID, err)
		return fallback
	}
	var decoded struct {
		Title    string   `json:"title"`
		Summary  string   `json:"summary"`
		Hook     string   `json:"hook"`
		Tags     []string `json:"tags"`
		Topics   []string `json:"topics"`
		Language string   `json:"language"`
	}
	if err := decodeLLMJSON(result, &decoded); err != nil {
		log.Printf("video studio: decode analysis project %d: %v", project.ID, err)
		return fallback
	}
	analysis := domain.VideoAnalysis{
		Title:    clipText(strings.TrimSpace(decoded.Title), 90),
		Summary:  strings.TrimSpace(decoded.Summary),
		Hook:     clipText(strings.TrimSpace(decoded.Hook), 160),
		Tags:     cleanList(decoded.Tags, 8),
		Topics:   cleanList(decoded.Topics, 5),
		Language: strings.TrimSpace(decoded.Language),
	}
	if analysis.Title == "" {
		analysis.Title = fallback.Title
	}
	if analysis.Summary == "" {
		analysis.Summary = fallback.Summary
	}
	return analysis
}

// buildShorts plans, ranks and renders up to five vertical clips.
func (v *VideoStudio) buildShorts(ctx context.Context, project *domain.VideoProject, wordsPath, dir string, duration float64) []domain.VideoShort {
	candidates, err := v.processor.PlanShorts(ctx, wordsPath, 12, filepath.Join(dir, "work"))
	if err != nil {
		log.Printf("video studio: plan shorts project %d: %v", project.ID, err)
	}
	if len(candidates) == 0 {
		candidates = evenlySpacedCandidates(duration, 5)
	}
	if len(candidates) == 0 {
		return []domain.VideoShort{}
	}

	planned := v.rankShorts(ctx, project, candidates)
	shorts := make([]domain.VideoShort, 0, len(planned))
	for i, plan := range planned {
		if i >= 5 {
			break
		}
		start := plan.candidate.Start
		end := plan.candidate.End
		if start > 0.25 {
			start -= 0.25
		}
		if end < duration-0.55 {
			end += 0.55
		}
		if end-start < 3 {
			continue
		}
		output := filepath.Join(dir, "shorts", fmt.Sprintf("short_%02d.mp4", i+1))
		req := ports.VideoClipRequest{
			SourcePath: project.SourcePath,
			OutputPath: output,
			Start:      start,
			End:        end,
			Vertical:   true,
			Captions:   len(project.Transcript.Words) > 0,
			WordsPath:  wordsPath,
			Upper:      true,
			Style:      "karaoke",
		}
		if err := v.processor.RenderClip(ctx, req); err != nil {
			log.Printf("video studio: render short %d project %d: %v", i+1, project.ID, err)
			continue
		}
		thumb := filepath.Join(dir, "shorts", fmt.Sprintf("short_%02d.jpg", i+1))
		if err := v.processor.Poster(ctx, output, thumb); err != nil {
			log.Printf("video studio: short poster %d project %d: %v", i+1, project.ID, err)
			thumb = ""
		}
		shorts = append(shorts, domain.VideoShort{
			Index:         len(shorts),
			Start:         start,
			End:           end,
			Title:         plan.title,
			Hook:          plan.hook,
			Reason:        plan.reason,
			Score:         plan.candidate.Score,
			FilePath:      output,
			ThumbnailPath: thumb,
			Renders:       map[string]string{},
		})
	}
	return shorts
}

type shortPlan struct {
	candidate ports.ShortCandidate
	title     string
	hook      string
	reason    string
}

// rankShorts asks the LLM to pick and narrate the best candidates, falling
// back to the locally highest-scored windows if the LLM is unavailable or
// returns HTML/invalid JSON.
func (v *VideoStudio) rankShorts(ctx context.Context, project *domain.VideoProject, candidates []ports.ShortCandidate) []shortPlan {
	fallback := make([]shortPlan, 0, len(candidates))
	for _, c := range candidates {
		fallback = append(fallback, shortPlan{candidate: c})
	}
	sort.SliceStable(fallback, func(i, j int) bool { return fallback[i].candidate.Score > fallback[j].candidate.Score })
	if len(fallback) > 5 {
		fallback = fallback[:5]
	}
	if v.llm == nil || len(candidates) == 0 {
		return fallback
	}

	type candidatePayload struct {
		Index int     `json:"index"`
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Score float64 `json:"score"`
		Text  string  `json:"text"`
	}
	payload := make([]candidatePayload, 0, len(candidates))
	for i, c := range candidates {
		payload = append(payload, candidatePayload{
			Index: i + 1, Start: c.Start, End: c.End, Score: c.Score,
			Text: clipText(c.Text, 700),
		})
	}
	encoded, _ := json.Marshal(map[string]any{
		"video_title": project.Title,
		"language":    displayLanguage(project.Language),
		"candidates":  payload,
	})
	userPrompt := fmt.Sprintf(`Choose the best standalone short-form clips from these candidate windows of a longer video.

%s

Rules:
- Pick at most 5 candidates. Prefer complete, self-contained ideas with a strong hook; avoid overlapping windows.
- Only use candidate "index" values from the list.
- Write "title" (max 60 chars), "hook" (one spoken-style opening line, max 100 chars) and "reason" (why it works, max 140 chars) in %s.
- Return ONLY valid JSON: {"shorts":[{"index":1,"title":"...","hook":"...","reason":"..."}]}`,
		string(encoded), displayLanguage(project.Language))

	result, err := v.runLLM(ctx, ports.VideoTaskRequest{
		SystemPrompt: "You are an expert short-form video editor who turns long videos into viral vertical clips. You are decisive, factual and return only JSON.",
		UserPrompt:   userPrompt,
		JSONMode:     true,
	})
	if err != nil {
		log.Printf("video studio: rank shorts project %d: %v", project.ID, err)
		return fallback
	}
	var decoded struct {
		Shorts []struct {
			Index  int    `json:"index"`
			Title  string `json:"title"`
			Hook   string `json:"hook"`
			Reason string `json:"reason"`
		} `json:"shorts"`
	}
	if err := decodeLLMJSON(result, &decoded); err != nil || len(decoded.Shorts) == 0 {
		if err != nil {
			log.Printf("video studio: decode shorts project %d: %v", project.ID, err)
		}
		return fallback
	}

	out := make([]shortPlan, 0, len(decoded.Shorts))
	used := map[int]bool{}
	for _, pick := range decoded.Shorts {
		idx := pick.Index - 1
		if idx < 0 || idx >= len(candidates) || used[idx] {
			continue
		}
		used[idx] = true
		out = append(out, shortPlan{
			candidate: candidates[idx],
			title:     clipText(strings.TrimSpace(pick.Title), 80),
			hook:      clipText(strings.TrimSpace(pick.Hook), 140),
			reason:    clipText(strings.TrimSpace(pick.Reason), 200),
		})
		if len(out) >= 5 {
			break
		}
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}

func (v *VideoStudio) runLLM(ctx context.Context, req ports.VideoTaskRequest) (string, error) {
	if v.llm == nil {
		return "", fmt.Errorf("no LLM configured")
	}
	resp, err := v.llm.RunVideoTask(ctx, req)
	if err != nil {
		return "", err
	}
	if resp == nil || strings.TrimSpace(resp.Text) == "" {
		return "", fmt.Errorf("empty LLM response")
	}
	return resp.Text, nil
}

// decodeLLMJSON tolerates markdown fences and leading prose around the JSON
// object, which some providers still emit in JSON mode.
func decodeLLMJSON(raw string, dst any) error {
	text := strings.TrimSpace(raw)
	if strings.HasPrefix(text, "```") {
		text = strings.TrimPrefix(text, "```")
		text = strings.TrimPrefix(text, "json")
		if idx := strings.LastIndex(text, "```"); idx >= 0 {
			text = text[:idx]
		}
		text = strings.TrimSpace(text)
	}
	if err := json.Unmarshal([]byte(text), dst); err == nil {
		return nil
	}
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start >= 0 && end > start {
		return json.Unmarshal([]byte(text[start:end+1]), dst)
	}
	return fmt.Errorf("no JSON object found in response")
}

func evenlySpacedCandidates(duration float64, n int) []ports.ShortCandidate {
	if duration < 5 || n <= 0 {
		return nil
	}
	length := 24.0
	if duration < length {
		length = duration
	}
	step := (duration - length) / float64(n)
	if step < 0.5 {
		n = 1
		step = 0
	}
	out := make([]ports.ShortCandidate, 0, n)
	for i := 0; i < n; i++ {
		start := float64(i) * step
		end := start + length
		if end > duration {
			end = duration
			start = end - length
		}
		out = append(out, ports.ShortCandidate{Start: start, End: end, Score: 0})
	}
	return out
}

func excerptFromSegments(segments []domain.VideoTranscriptSegment, max int) string {
	var b strings.Builder
	for _, seg := range segments {
		if b.Len()+len(seg.Text)+1 > max {
			break
		}
		b.WriteString(seg.Text)
		b.WriteString(" ")
	}
	return strings.TrimSpace(b.String())
}

func firstSentence(segments []domain.VideoTranscriptSegment) string {
	if len(segments) == 0 {
		return ""
	}
	return clipText(strings.TrimSpace(segments[0].Text), 160)
}

func cleanList(values []string, max int) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimPrefix(strings.TrimSpace(value), "#")
		value = strings.TrimSpace(value)
		if value == "" || seen[strings.ToLower(value)] {
			continue
		}
		seen[strings.ToLower(value)] = true
		out = append(out, clipText(value, 60))
		if len(out) >= max {
			break
		}
	}
	return out
}

func clipText(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return strings.TrimSpace(string(runes[:max]))
}

func displayLanguage(code string) string {
	if code == "" {
		return "English"
	}
	return domain.CaptionLanguageLabel(code)
}

// formatSRT renders timed segments as SubRip.
func formatSRT(segments []domain.VideoTranscriptSegment) string {
	var b strings.Builder
	number := 0
	for _, seg := range segments {
		if strings.TrimSpace(seg.Text) == "" {
			continue
		}
		number++
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", number, srtTimestamp(seg.Start), srtTimestamp(seg.End), strings.TrimSpace(seg.Text))
	}
	return b.String()
}

// formatVTT renders timed segments as WebVTT.
func formatVTT(segments []domain.VideoTranscriptSegment) string {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, seg := range segments {
		if strings.TrimSpace(seg.Text) == "" {
			continue
		}
		fmt.Fprintf(&b, "%s --> %s\n%s\n\n", vttTimestamp(seg.Start), vttTimestamp(seg.End), strings.TrimSpace(seg.Text))
	}
	return b.String()
}

func srtTimestamp(seconds float64) string {
	if seconds < 0 {
		seconds = 0
	}
	ms := int(seconds*1000 + 0.5)
	h := ms / 3600000
	ms %= 3600000
	m := ms / 60000
	ms %= 60000
	s := ms / 1000
	ms %= 1000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, ms)
}

func vttTimestamp(seconds float64) string {
	return strings.Replace(srtTimestamp(seconds), ",", ".", 1)
}
