package application

// video_studio_shorts.go picks the moments that become shorts. Candidates
// come from two sources: coherent speech windows (vf plan-shorts) and an
// excitement curve built from per-second motion, loudness and shot cuts
// (vf activity), so videos with little or no narration (fights, sports,
// music, gameplay) get their peak moments instead of the opening or blind
// evenly spaced windows. A cheap vision model then looks at a frame grid of
// every candidate and picks, orders and titles the final shorts.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

const (
	// autoShortsSecondsPerShort sets the automatic count: one short per
	// started 90 seconds of source, capped at domain.MaxVideoShorts.
	autoShortsSecondsPerShort = 90.0
	shortPadBefore            = 0.25
	shortPadAfter             = 0.55
	// shortTitleSeconds is how long the summary title stays on screen.
	shortTitleSeconds  = 3.5
	maxShortCandidates = 10
	candidateGap       = 0.5
	sheetFrames        = 6
	sheetColumns       = 3
	sheetCellWidth     = 320
	sheetWorkers       = 3
)

// shortsSpec is the resolved plan for one project: window bounds (before
// padding) and how many shorts to aim for.
type shortsSpec struct {
	MinLen, MaxLen float64
	// Target is the number of shorts to produce; Minimum the fewest the
	// ranking may return before local picks fill the gap.
	Target, Minimum int
	Explicit        bool
	// Whole is set when the video is shorter than the minimum length: the
	// only short is the whole video.
	Whole bool
}

// shortMoment is a candidate window with the local signals behind it.
type shortMoment struct {
	ports.ShortCandidate
	// Speech and Action are 0..1 strengths of narration and on-screen
	// activity; Score (in ShortCandidate) is their weighted blend.
	Speech float64
	Action float64
	Source string
}

func resolveShortsSpec(opts domain.VideoShortsOptions, duration float64) shortsSpec {
	opts = opts.Normalized()
	lo, hi := opts.DurationBounds()
	spec := shortsSpec{MinLen: lo, MaxLen: hi - 1, Explicit: opts.Count > 0}
	if duration <= 0 {
		return spec
	}
	if duration < lo+shortPadBefore+shortPadAfter {
		spec.Whole = true
		spec.MinLen, spec.MaxLen = duration, duration
		spec.Target, spec.Minimum = 1, 1
		return spec
	}
	if spec.MaxLen > duration {
		spec.MaxLen = duration
	}
	fit := int(math.Floor((duration + candidateGap) / (lo + candidateGap)))
	if spec.Explicit {
		spec.Target = opts.Count
		spec.Minimum = opts.Count
	} else {
		spec.Target = int(math.Ceil(duration / autoShortsSecondsPerShort))
		spec.Target = max(1, min(spec.Target, domain.MaxVideoShorts))
		spec.Minimum = int(math.Ceil(float64(spec.Target) * 0.6))
	}
	spec.Target = max(1, min(spec.Target, fit))
	spec.Minimum = max(1, min(spec.Minimum, spec.Target))
	return spec
}

// activityLengths are the window lengths tried on the excitement curve.
func (s shortsSpec) activityLengths(explicitLength bool) []float64 {
	var lengths []float64
	if explicitLength {
		lengths = []float64{s.MinLen, math.Round((s.MinLen + s.MaxLen) / 2), s.MaxLen}
	} else {
		lengths = []float64{20, 30, 45}
	}
	out := make([]float64, 0, len(lengths))
	for _, length := range lengths {
		length = math.Max(s.MinLen, math.Min(length, s.MaxLen))
		if !slices.Contains(out, length) {
			out = append(out, length)
		}
	}
	return out
}

// excitementCurve blends per-second motion, loudness, sudden loudness
// surges (impacts, crowd roars) and shot cuts into a 0..1 curve. Motion and
// loudness are percentile-ranked so the curve adapts to each video.
func excitementCurve(activity *ports.VideoActivity) []float64 {
	if activity == nil {
		return nil
	}
	n := max(len(activity.Motion), len(activity.Audio))
	if n == 0 {
		return nil
	}
	motion := percentileRanks(padSeries(activity.Motion, n, 0))
	loud := padSeries(activity.Audio, n, -90)
	audio := percentileRanks(loud)
	step := activity.Step
	if step <= 0 {
		step = 1
	}
	cutsPerBin := make([]float64, n)
	for _, cut := range activity.Cuts {
		if i := int(cut / step); i >= 0 && i < n {
			cutsPerBin[i]++
		}
	}
	raw := make([]float64, n)
	for i := range raw {
		baseline, count := 0.0, 0
		for j := max(0, i-6); j < i; j++ {
			baseline += loud[j]
			count++
		}
		surge := 0.0
		if count > 0 {
			surge = clamp01((loud[i] - baseline/float64(count)) / 12)
		}
		cuts := 0.0
		for j := max(0, i-2); j <= min(n-1, i+2); j++ {
			cuts += cutsPerBin[j]
		}
		raw[i] = 0.45*motion[i] + 0.30*audio[i] + 0.15*surge + 0.10*clamp01(cuts/3)
	}
	smoothed := make([]float64, n)
	for i := range raw {
		sum, count := 0.0, 0
		for j := max(0, i-1); j <= min(n-1, i+1); j++ {
			sum += raw[j]
			count++
		}
		smoothed[i] = sum / float64(count)
	}
	return smoothed
}

// actionMoments slides windows of each length over the excitement curve and
// greedily keeps the best non-overlapping ones. Starts snap to a nearby shot
// cut so clips open on a clean frame.
func actionMoments(curve []float64, step float64, lengths []float64, spec shortsSpec, duration float64, cuts []float64, limit int) []shortMoment {
	if len(curve) == 0 || len(lengths) == 0 || limit <= 0 {
		return nil
	}
	if step <= 0 {
		step = 1
	}
	prefix := make([]float64, len(curve)+1)
	for i, value := range curve {
		prefix[i+1] = prefix[i] + value
	}
	type window struct{ start, end, score float64 }
	var windows []window
	span := spec.MaxLen - spec.MinLen
	for _, length := range lengths {
		bins := int(math.Round(length / step))
		if bins <= 0 || bins > len(curve) {
			continue
		}
		bonus := 0.0
		if span > 0 {
			bonus = 0.06 * (length - spec.MinLen) / span
		}
		for s := 0; s+bins <= len(curve); s++ {
			mean := (prefix[s+bins] - prefix[s]) / float64(bins)
			peak := slices.Max(curve[s : s+bins])
			start := float64(s) * step
			end := math.Min(duration, start+length)
			windows = append(windows, window{start: start, end: end, score: 0.65*mean + 0.35*peak + bonus})
		}
	}
	sort.SliceStable(windows, func(i, j int) bool { return windows[i].score > windows[j].score })
	var out []shortMoment
	for _, w := range windows {
		if len(out) >= limit {
			break
		}
		start, end := snapToCut(w.start, w.end, cuts, duration)
		if overlapsAny(out, start, end) || !leavesRoom(out, start, end, spec, duration) {
			continue
		}
		out = append(out, shortMoment{
			ShortCandidate: ports.ShortCandidate{Start: round2(start), End: round2(end), Score: w.score},
			Action:         clamp01(w.score),
			Source:         "action",
		})
	}
	return out
}

func snapToCut(start, end float64, cuts []float64, duration float64) (float64, float64) {
	length := end - start
	best, bestDist := start, math.Inf(1)
	for _, cut := range cuts {
		if cut < start-2 || cut > start+1 {
			continue
		}
		if dist := math.Abs(cut - start); dist < bestDist {
			best, bestDist = cut, dist
		}
	}
	if best+length > duration {
		return start, end
	}
	return best, best + length
}

// fitWindow grows or trims a speech window to the length bounds, keeping
// it inside the video.
func fitWindow(start, end float64, spec shortsSpec, duration float64) (float64, float64) {
	if length := end - start; length < spec.MinLen {
		extra := spec.MinLen - length
		start -= extra * 0.3
		end += extra * 0.7
	}
	if end-start > spec.MaxLen {
		end = start + spec.MaxLen
	}
	if start < 0 {
		end -= start
		start = 0
	}
	if end > duration {
		start -= end - duration
		end = duration
	}
	return round2(math.Max(0, start)), round2(end)
}

// mergeMoments blends speech and action candidates into one pool of
// non-overlapping windows, best first. speechWeight grows with how much of
// the video is narrated.
func mergeMoments(speech, action []shortMoment, curve []float64, step float64, transcript domain.VideoTranscript, spec shortsSpec, duration float64, limit int) []shortMoment {
	coverage := 0.0
	for _, seg := range transcript.Segments {
		coverage += math.Max(0, seg.End-seg.Start)
	}
	if duration > 0 {
		coverage /= duration
	}
	speechWeight := math.Max(0.15, math.Min(0.8, coverage*1.1))
	if len(curve) == 0 {
		speechWeight = 1
	}

	all := make([]shortMoment, 0, len(speech)+len(action))
	for _, m := range speech {
		m.Action = windowAction(curve, step, m.Start, m.End)
		all = append(all, m)
	}
	for _, m := range action {
		m.Speech = 0.75 * speechShare(transcript.Segments, m.Start, m.End)
		m.Text = wordsInWindow(transcript.Words, m.Start, m.End)
		all = append(all, m)
	}
	for i := range all {
		all[i].Score = round3(speechWeight*all[i].Speech + (1-speechWeight)*all[i].Action)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Score > all[j].Score })
	out := make([]shortMoment, 0, limit)
	for _, m := range all {
		if len(out) >= limit {
			break
		}
		if !overlapsAny(out, m.Start, m.End) && leavesRoom(out, m.Start, m.End, spec, duration) {
			out = append(out, m)
		}
	}
	return out
}

// freeGaps lists the stretches of [0, duration] where a new window fits
// without overlapping chosen ones (candidateGap spacing included).
func freeGaps(chosen []shortMoment, duration float64) [][2]float64 {
	sorted := slices.Clone(chosen)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Start < sorted[j].Start })
	var gaps [][2]float64
	cursor := 0.0
	for _, c := range sorted {
		if end := c.Start - candidateGap; end > cursor {
			gaps = append(gaps, [2]float64{cursor, end})
		}
		cursor = math.Max(cursor, c.End+candidateGap)
	}
	if duration > cursor {
		gaps = append(gaps, [2]float64{cursor, duration})
	}
	return gaps
}

// windowsThatFit counts how many more minLen windows fit around chosen.
func windowsThatFit(chosen []shortMoment, duration, minLen float64) int {
	n := 0
	for _, g := range freeGaps(chosen, duration) {
		n += int(math.Floor((g[1] - g[0] + candidateGap + 1e-6) / (minLen + candidateGap)))
	}
	return n
}

// leavesRoom reports whether adding [start, end] to chosen still leaves
// space for the windows needed to reach spec.Target, so greedy picks never
// fragment the timeline below the requested count.
func leavesRoom(chosen []shortMoment, start, end float64, spec shortsSpec, duration float64) bool {
	need := spec.Target - len(chosen) - 1
	if need <= 0 {
		return true
	}
	with := append(slices.Clip(chosen), shortMoment{ShortCandidate: ports.ShortCandidate{Start: start, End: end}})
	return windowsThatFit(with, duration, spec.MinLen) >= need
}

// fillGaps adds windows in the free time between pool windows until the
// pool reaches spec.Target. Each goes on the most exciting stretch of its
// gap that still leaves room for the rest; without an activity curve the
// windows are centred in their gaps so they spread across the video.
func fillGaps(pool []shortMoment, spec shortsSpec, length float64, curve []float64, step float64, transcript domain.VideoTranscript, duration float64) []shortMoment {
	for len(pool) < spec.Target && len(pool) < maxShortCandidates {
		var best shortMoment
		bestScore := math.Inf(-1)
		for _, g := range freeGaps(pool, duration) {
			span := g[1] - g[0]
			if span+1e-6 < spec.MinLen {
				continue
			}
			l := math.Max(spec.MinLen, math.Min(length, span))
			last := g[1] - l
			for s := g[0]; ; s++ {
				s = math.Min(s, last)
				start, end := round2(math.Max(0, s)), round2(math.Min(duration, s+l))
				if !overlapsAny(pool, start, end) && leavesRoom(pool, start, end, spec, duration) {
					action := windowAction(curve, step, start, end)
					score := action - 0.01*math.Abs((start+end)/2-(g[0]+g[1])/2)/span
					if score > bestScore {
						bestScore = score
						best = shortMoment{
							ShortCandidate: ports.ShortCandidate{Start: start, End: end},
							Action:         action,
							Speech:         0.75 * speechShare(transcript.Segments, start, end),
							Source:         "gap",
						}
					}
				}
				if s >= last {
					break
				}
			}
		}
		if math.IsInf(bestScore, -1) {
			break
		}
		best.Text = wordsInWindow(transcript.Words, best.Start, best.End)
		pool = append(pool, best)
	}
	return pool
}

func windowAction(curve []float64, step, start, end float64) float64 {
	if len(curve) == 0 {
		return 0
	}
	if step <= 0 {
		step = 1
	}
	from := max(0, int(start/step))
	to := min(len(curve), int(math.Ceil(end/step)))
	if to <= from {
		return 0
	}
	sum := 0.0
	for _, value := range curve[from:to] {
		sum += value
	}
	return clamp01(0.65*sum/float64(to-from) + 0.35*slices.Max(curve[from:to]))
}

func speechShare(segments []domain.VideoTranscriptSegment, start, end float64) float64 {
	if end <= start {
		return 0
	}
	covered := 0.0
	for _, seg := range segments {
		covered += math.Max(0, math.Min(seg.End, end)-math.Max(seg.Start, start))
	}
	return clamp01(covered / (end - start))
}

func wordsInWindow(words []domain.VideoTranscriptWord, start, end float64) string {
	var b strings.Builder
	for _, w := range words {
		if w.Start < start || w.End > end {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(strings.TrimSpace(w.Text))
	}
	return b.String()
}

func overlapsAny(chosen []shortMoment, start, end float64) bool {
	for _, c := range chosen {
		if start < c.End+candidateGap && end > c.Start-candidateGap {
			return true
		}
	}
	return false
}

// shortMoments gathers the candidate pool for a project.
func (v *VideoStudio) shortMoments(ctx context.Context, project *domain.VideoProject, wordsPath string, duration float64, spec shortsSpec) []shortMoment {
	if spec.Whole {
		if duration < 3 {
			return nil
		}
		return []shortMoment{{
			ShortCandidate: ports.ShortCandidate{Start: 0, End: round2(duration), Text: clipText(wordsInWindow(project.Transcript.Words, 0, duration), 700), Score: 1},
			Source:         "whole",
		}}
	}

	var speech []shortMoment
	if len(project.Transcript.Words) > 0 {
		planned, err := v.processor.PlanShorts(ctx, ports.ShortPlanRequest{
			WordsPath: wordsPath, Limit: 12, MinDuration: spec.MinLen, MaxDuration: spec.MaxLen,
		})
		if err != nil {
			log.Printf("video studio: plan shorts project %d: %v", project.ID, err)
		}
		best := 0.0
		for _, c := range planned {
			best = math.Max(best, c.Score)
		}
		for _, c := range planned {
			start, end := fitWindow(c.Start, c.End, spec, duration)
			strength := 0.0
			if best > 0 {
				strength = c.Score / best
			}
			if start != c.Start || end != c.End {
				c.Text = wordsInWindow(project.Transcript.Words, start, end)
			}
			c.Start, c.End = start, end
			speech = append(speech, shortMoment{ShortCandidate: c, Speech: strength, Source: "speech"})
		}
	}

	var (
		curve []float64
		step  = 1.0
		cuts  []float64
	)
	activity, err := v.processor.Activity(ctx, project.SourcePath)
	if err != nil {
		log.Printf("video studio: activity project %d: %v", project.ID, err)
	} else if activity != nil {
		curve, cuts = excitementCurve(activity), activity.Cuts
		if activity.Step > 0 {
			step = activity.Step
		}
	}
	explicitLength := project.ShortsOptions.Normalized().Length != domain.ShortsLengthAuto
	action := actionMoments(curve, step, spec.activityLengths(explicitLength), spec, duration, cuts, maxShortCandidates)

	pool := mergeMoments(speech, action, curve, step, project.Transcript, spec, duration, maxShortCandidates)
	pool = fillGaps(pool, spec, spec.activityLengths(explicitLength)[0], curve, step, project.Transcript, duration)
	for i := range pool {
		pool[i].Text = clipText(pool[i].Text, 700)
	}
	return pool
}

// candidateSheets renders a small frame grid for every candidate so the
// vision model can judge moments that have no narration. Entries are nil
// where rendering failed.
func (v *VideoStudio) candidateSheets(ctx context.Context, project *domain.VideoProject, moments []shortMoment, workdir string) [][]byte {
	sheets := make([][]byte, len(moments))
	if v.visionRunner() == nil || len(moments) < 2 {
		return sheets
	}
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		log.Printf("video studio: candidate sheets dir project %d: %v", project.ID, err)
		return sheets
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, sheetWorkers)
	for i, m := range moments {
		wg.Add(1)
		go func(i int, m shortMoment) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			path := filepath.Join(workdir, fmt.Sprintf("candidate_%02d.jpg", i+1))
			defer os.Remove(path)
			if err := v.processor.ContactSheet(ctx, ports.ContactSheetRequest{
				SourcePath: project.SourcePath, OutputPath: path,
				Frames: sheetFrames, Columns: sheetColumns, CellWidth: sheetCellWidth,
				Start: m.Start, End: m.End,
			}); err != nil {
				log.Printf("video studio: candidate sheet %d project %d: %v", i+1, project.ID, err)
				return
			}
			if data, err := os.ReadFile(path); err == nil {
				sheets[i] = data
			}
		}(i, m)
	}
	wg.Wait()
	return sheets
}

type shortPlan struct {
	candidate ports.ShortCandidate
	title     string
	hook      string
	reason    string
	// overlay maps a language code to the on-screen summary title.
	overlay map[string]string
}

// rankShorts asks the (vision) LLM to pick, order and title the best
// candidates, and fills up to the requested count with the locally
// best-scored windows when the model returns fewer or fails.
func (v *VideoStudio) rankShorts(ctx context.Context, project *domain.VideoProject, moments []shortMoment, sheets [][]byte, spec shortsSpec) []shortPlan {
	target := max(1, spec.Target)
	minimum := max(1, min(spec.Minimum, target))
	local := make([]int, len(moments))
	for i := range local {
		local[i] = i
	}
	sort.SliceStable(local, func(a, b int) bool { return moments[local[a]].Score > moments[local[b]].Score })
	fill := func(out []shortPlan, used map[int]bool, upTo int) []shortPlan {
		for _, idx := range local {
			if len(out) >= upTo {
				break
			}
			if !used[idx] {
				used[idx] = true
				out = append(out, shortPlan{candidate: moments[idx].ShortCandidate})
			}
		}
		return out
	}
	fallback := func() []shortPlan { return fill(nil, map[int]bool{}, target) }
	if len(moments) == 0 {
		return nil
	}
	if v.visionRunner() == nil {
		return fallback()
	}

	overlayLangs := shortOverlayLanguages(project)
	type candidatePayload struct {
		Index   int     `json:"index"`
		Image   int     `json:"frames_image,omitempty"`
		Start   float64 `json:"start"`
		End     float64 `json:"end"`
		Seconds float64 `json:"seconds"`
		Speech  float64 `json:"speech"`
		Action  float64 `json:"action"`
		Text    string  `json:"transcript,omitempty"`
	}
	payload := make([]candidatePayload, 0, len(moments))
	var images [][]byte
	for i, m := range moments {
		p := candidatePayload{
			Index: i + 1, Start: m.Start, End: m.End, Seconds: round2(m.End - m.Start),
			Speech: round2(m.Speech), Action: round2(m.Action), Text: m.Text,
		}
		if i < len(sheets) && len(sheets[i]) > 0 {
			images = append(images, sheets[i])
			p.Image = len(images)
		}
		payload = append(payload, p)
	}
	encoded, _ := json.Marshal(map[string]any{
		"video_title":   project.Title,
		"video_summary": clipText(project.Analysis.Summary, 600),
		"language":      displayLanguage(project.Language),
		"duration":      round2(project.DurationSeconds),
		"candidates":    payload,
	})
	countRule := fmt.Sprintf("Return exactly %d shorts.", target)
	if !spec.Explicit && minimum < target {
		countRule = fmt.Sprintf("Return between %d and %d shorts; go below %d only if the remaining candidates are clearly weak.", minimum, target, target)
	}
	overlayExample := make([]string, 0, len(overlayLangs))
	for _, lang := range overlayLangs {
		overlayExample = append(overlayExample, fmt.Sprintf("%q:\"...\"", lang))
	}
	imageNote := "No frame images are attached; judge from the transcript and the speech/action scores."
	if len(images) > 0 {
		imageNote = fmt.Sprintf("%d images are attached. Image k (\"frames_image\": k) is a 3x2 grid of %d frames sampled evenly across that candidate, in time order left-to-right, top-to-bottom.", len(images), sheetFrames)
	}
	userPrompt := fmt.Sprintf(`Choose the best standalone vertical short-form clips from these candidate windows of a longer video.

%s

%s
"speech" (0-1) is how strong the narration is and "action" (0-1) how much visual motion, loudness and cutting the window has.

Rules:
- %s Order them best first. Only use "index" values from the list; never pick the same index twice.
- Many videos have little or no narration (fights, sports, music, gameplay, vlogs). Judge those by the frames: prefer peak action and payoffs (knockdowns, big hits, goals, tricks, reactions, reveals) over intros, title cards, idle or transition moments.
- For talking videos prefer complete, self-contained ideas with a strong hook.
- "title" (max 60 chars), "hook" (max 100 chars) and "reason" (max 140 chars) are written in %s.
- "overlay" is the on-screen summary title shown for the first seconds of the short, so viewers instantly know what they are about to watch: max 40 characters, punchy, no emoji, no hashtags, no quotes, factual (do not invent names that are neither visible nor spoken). Write it natively (not word-for-word) in every language key: %s.
- Return ONLY valid JSON: {"shorts":[{"index":1,"title":"...","hook":"...","reason":"...","overlay":{%s}}]}`,
		string(encoded), imageNote, countRule, displayLanguage(project.Language), strings.Join(overlayLangs, ", "), strings.Join(overlayExample, ","))

	result, err := v.runVisionLLM(ctx, ports.VideoTaskRequest{
		SystemPrompt: "You are an expert short-form video editor who turns long videos into viral vertical clips for TikTok, Reels and YouTube Shorts. You judge moments from frames and transcripts, are decisive and factual, and return only JSON.",
		UserPrompt:   userPrompt,
		Images:       images,
		JSONMode:     true,
	})
	if err != nil {
		log.Printf("video studio: rank shorts project %d: %v", project.ID, err)
		return fallback()
	}
	var decoded struct {
		Shorts []struct {
			Index   int               `json:"index"`
			Title   string            `json:"title"`
			Hook    string            `json:"hook"`
			Reason  string            `json:"reason"`
			Overlay map[string]string `json:"overlay"`
		} `json:"shorts"`
	}
	if err := decodeLLMJSON(result, &decoded); err != nil || len(decoded.Shorts) == 0 {
		if err != nil {
			log.Printf("video studio: decode shorts project %d: %v", project.ID, err)
		}
		return fallback()
	}

	out := make([]shortPlan, 0, target)
	used := map[int]bool{}
	for _, pick := range decoded.Shorts {
		idx := pick.Index - 1
		if idx < 0 || idx >= len(moments) || used[idx] {
			continue
		}
		used[idx] = true
		overlay := map[string]string{}
		for lang, text := range pick.Overlay {
			lang = strings.ToLower(strings.TrimSpace(lang))
			text = cleanOverlay(text)
			if text != "" && slices.Contains(overlayLangs, lang) {
				overlay[lang] = text
			}
		}
		out = append(out, shortPlan{
			candidate: moments[idx].ShortCandidate,
			title:     clipText(strings.TrimSpace(pick.Title), 80),
			hook:      clipText(strings.TrimSpace(pick.Hook), 140),
			reason:    clipText(strings.TrimSpace(pick.Reason), 200),
			overlay:   overlay,
		})
		if len(out) >= target {
			break
		}
	}
	return fill(out, used, minimum)
}

// shortOverlayLanguage is the language of the main (karaoke) short's title:
// the spoken language, else the analysis language, else English.
func shortOverlayLanguage(project *domain.VideoProject) string {
	for _, lang := range []string{project.Transcript.Language, project.Language, project.Analysis.Language} {
		lang = strings.ToLower(strings.TrimSpace(lang))
		if lang != "" && lang != "auto" {
			return lang
		}
	}
	return "en"
}

func shortOverlayLanguages(project *domain.VideoProject) []string {
	langs := []string{shortOverlayLanguage(project)}
	for _, lang := range domain.CaptionLanguages {
		if !slices.Contains(langs, lang) {
			langs = append(langs, lang)
		}
	}
	return langs
}

func cleanOverlay(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	text = strings.Trim(text, "\"'“”«»#")
	return clipText(strings.TrimSpace(text), 60)
}

// visionRunner is the model used to rank shorts: the dedicated cheap vision
// model when configured, else the main LLM.
func (v *VideoStudio) visionRunner() ports.VideoTaskRunner {
	if v.vision != nil {
		return v.vision
	}
	if v.llm != nil {
		return v.llm
	}
	return nil
}

// runVisionLLM tries the vision model first and falls back to the main LLM.
func (v *VideoStudio) runVisionLLM(ctx context.Context, req ports.VideoTaskRequest) (string, error) {
	var runners []ports.VideoTaskRunner
	if v.vision != nil {
		runners = append(runners, v.vision)
	}
	if v.llm != nil {
		runners = append(runners, v.llm)
	}
	if len(runners) == 0 {
		return "", fmt.Errorf("no LLM configured")
	}
	var lastErr error
	for _, runner := range runners {
		resp, err := runner.RunVideoTask(ctx, req)
		if err == nil && resp != nil && strings.TrimSpace(resp.Text) != "" {
			return resp.Text, nil
		}
		if err == nil {
			err = fmt.Errorf("empty LLM response")
		}
		lastErr = err
	}
	return "", lastErr
}

func percentileRanks(values []float64) []float64 {
	n := len(values)
	out := make([]float64, n)
	if n <= 1 {
		for i := range out {
			out[i] = 0.5
		}
		return out
	}
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return values[idx[a]] < values[idx[b]] })
	for i := 0; i < n; {
		j := i
		for j+1 < n && values[idx[j+1]] == values[idx[i]] {
			j++
		}
		rank := float64(i+j) / 2 / float64(n-1)
		for k := i; k <= j; k++ {
			out[idx[k]] = rank
		}
		i = j + 1
	}
	return out
}

func padSeries(values []float64, n int, fill float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		if i < len(values) && !math.IsNaN(values[i]) && !math.IsInf(values[i], 0) {
			out[i] = values[i]
		} else {
			out[i] = fill
		}
	}
	return out
}

func clamp01(value float64) float64 { return math.Max(0, math.Min(1, value)) }

func round2(value float64) float64 { return math.Round(value*100) / 100 }

func round3(value float64) float64 { return math.Round(value*1000) / 1000 }
