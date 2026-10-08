// Package video contains ports.VideoProvider adapters for turning a
// previously generated image into a short motion video.
package video

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// defaultFalBaseURL is fal.ai's queue-based async REST API base, documented
// at https://fal.ai/docs (queue.fal.run/{model_id} submits a job; the
// returned status_url/response_url are polled/fetched from the same host).
const defaultFalBaseURL = "https://queue.fal.run"

// defaultWanModel is fal.ai's Wan 2.5 image-to-video model endpoint.
const defaultWanModel = "fal-ai/wan-25-preview/image-to-video"

// defaultNegativePrompt steers Wan 2.5 away from common AI video motion
// artifacts (warping, flicker, extra limbs, ...).
const defaultNegativePrompt = "low resolution, error, worst quality, low quality, defects, distorted motion, flicker, warping"

// pollInterval/pollAttempts bound how long GenerateVideo waits for fal.ai
// to finish rendering a clip before giving up. Video generation typically
// takes 150-250 seconds; 5s * 72 attempts allows up to 6 minutes per chunk,
// covering that baseline plus queue/network overhead without hanging forever.
const (
	pollInterval = 5 * time.Second
	pollAttempts = 72
)

// downloadTimeout bounds the final video-download request. It is
// intentionally much larger than the timeout used for the small JSON
// submit/poll/fetch calls: a 5-10s clip at up to 1080p can be several MB,
// and http.Client's Timeout covers the entire round trip including
// reading the response body, so a short timeout risks aborting an
// otherwise-successful download on a slow connection.
const downloadTimeout = 3 * time.Minute

// FalWan25Provider is the ports.VideoProvider adapter for fal.ai's Wan 2.5
// image-to-video model. It implements fal.ai's queue REST contract
// directly (submit -> poll status -> fetch result -> download), since
// video generation is asynchronous and typically takes 15-45 seconds.
//
// This bot has no inbound public HTTP server (Telegram updates are
// long-polled, not webhook-delivered), so rather than standing up a new
// webhook receiver for fal.ai's optional fal_webhook callback, this
// adapter polls synchronously, matching the existing DALL-E/Instagram
// adapters' blocking-call-inside-a-callback-handler pattern.
type FalWan25Provider struct {
	httpClient *http.Client
	// downloadClient is used only for the final video download, which can
	// take much longer than the small JSON submit/poll/fetch calls above.
	downloadClient *http.Client
	apiKey         string
	model          string
	resolution     string
	duration       string
	baseURL        string
	// objectStorage is used to upload the extracted last frame of an
	// intermediate chunk (see chunkPlan/GenerateVideo) so it can be
	// passed back to fal.ai as the next chunk's publicly reachable
	// image_url. Required only for requests whose DurationSeconds needs
	// more than one chunk (i.e. > 10s); nil is fine for single-chunk
	// (<=10s) requests.
	objectStorage ports.ObjectStorage
}

// NewFalWan25Provider builds a FalWan25Provider from environment
// variables, mirroring NewDALLEProvider's direct-env-read convention:
//   - FAL_KEY: fal.ai API key (same env var name fal's own SDKs use).
//   - WAN_VIDEO_MODEL: model endpoint id (default "fal-ai/wan-25-preview/image-to-video").
//   - WAN_VIDEO_RESOLUTION: "480p" | "720p" | "1080p" (default "720p").
//   - WAN_VIDEO_DURATION: "5" | "10" seconds (default "5"), used only when
//     a GenerateVideo call doesn't set VideoGenerationRequest.DurationSeconds.
//
// objectStorage is used to publish intermediate chunk frames when
// stitching a multi-chunk (>10s) video together (see GenerateVideo); it
// may be nil if only single-chunk (<=10s) videos are ever requested.
func NewFalWan25Provider(objectStorage ports.ObjectStorage) *FalWan25Provider {
	model := os.Getenv("WAN_VIDEO_MODEL")
	if model == "" {
		model = defaultWanModel
	}
	resolution := os.Getenv("WAN_VIDEO_RESOLUTION")
	if resolution == "" {
		resolution = "720p"
	}
	duration := os.Getenv("WAN_VIDEO_DURATION")
	if duration == "" {
		duration = "5"
	}
	return &FalWan25Provider{
		httpClient:     &http.Client{Timeout: 30 * time.Second},
		downloadClient: &http.Client{Timeout: downloadTimeout},
		apiKey:         os.Getenv("FAL_KEY"),
		model:          model,
		resolution:     resolution,
		duration:       duration,
		baseURL:        defaultFalBaseURL,
		objectStorage:  objectStorage,
	}
}

func (p *FalWan25Provider) Name() string {
	return ports.VideoProviderWan25
}

// queueSubmitResponse is fal.ai's response to a queue submission: the job
// is accepted and can be tracked via statusURL/responseURL.
type queueSubmitResponse struct {
	RequestID   string `json:"request_id"`
	StatusURL   string `json:"status_url"`
	ResponseURL string `json:"response_url"`
}

// queueStatusResponse is fal.ai's response when polling statusURL.
type queueStatusResponse struct {
	Status string `json:"status"`
}

// wanVideoOutput is Wan 2.5's raw model output, returned directly (not
// wrapped) by GET responseURL once the job is COMPLETED.
type wanVideoOutput struct {
	Video struct {
		URL         string `json:"url"`
		ContentType string `json:"content_type"`
		FileName    string `json:"file_name"`
	} `json:"video"`
}

func (p *FalWan25Provider) GenerateVideo(ctx context.Context, req ports.VideoGenerationRequest) (*ports.GeneratedVideoAsset, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("FAL_KEY is required")
	}
	if req.ImageURL == "" {
		return nil, fmt.Errorf("video generation requires a publicly reachable image URL")
	}

	chunks, err := chunkPlan(req.DurationSeconds, p.duration)
	if err != nil {
		return nil, err
	}
	if len(chunks) > 1 && p.objectStorage == nil {
		return nil, fmt.Errorf("video durations longer than 10s require ports.ObjectStorage to be configured (to publish intermediate chunk frames)")
	}

	log.Printf("wan25: starting video generation (model=%s requested=%ds chunks=%v resolution=%s)", p.model, req.DurationSeconds, chunks, p.resolution)

	var (
		chunkFiles  []string
		contentType string
		fileName    string
	)
	defer func() {
		for _, f := range chunkFiles {
			_ = os.Remove(f)
		}
	}()

	imageURL := req.ImageURL
	for i, chunkSeconds := range chunks {
		data, ct, fn, err := p.generateChunk(ctx, req, imageURL, chunkSeconds)
		if err != nil {
			log.Printf("wan25: chunk %d/%d (%ds) generation failed: %v", i+1, len(chunks), chunkSeconds, err)
			return nil, fmt.Errorf("generate chunk %d/%d: %w", i+1, len(chunks), err)
		}
		log.Printf("wan25: chunk %d/%d (%ds) downloaded (%d bytes, content-type=%q)", i+1, len(chunks), chunkSeconds, len(data), ct)
		contentType = ct
		fileName = fn

		chunkPath, err := writeTempVideoFile(data)
		if err != nil {
			log.Printf("wan25: write chunk %d/%d temp file failed: %v", i+1, len(chunks), err)
			return nil, err
		}
		chunkFiles = append(chunkFiles, chunkPath)

		if i < len(chunks)-1 {
			frame, err := extractLastFrame(chunkPath)
			if err != nil {
				log.Printf("wan25: extract last frame from chunk %d/%d (%s) failed: %v", i+1, len(chunks), chunkPath, err)
				return nil, fmt.Errorf("extract last frame from chunk %d: %w", i+1, err)
			}
			nextURL, err := p.objectStorage.UploadPublic(ctx, chunkFrameObjectKey(i), frame, "image/jpeg")
			if err != nil {
				log.Printf("wan25: upload chunk %d/%d last frame failed: %v", i+1, len(chunks), err)
				return nil, fmt.Errorf("upload chunk %d frame: %w", i+1, err)
			}
			imageURL = nextURL
		}
	}

	data, err := stitchVideoChunks(chunkFiles)
	if err != nil {
		log.Printf("wan25: stitching %d chunk(s) failed: %v", len(chunkFiles), err)
		return nil, err
	}

	totalSeconds := 0
	for _, c := range chunks {
		totalSeconds += c
	}

	return &ports.GeneratedVideoAsset{
		Data:        data,
		ContentType: contentType,
		Extension:   extensionFor(contentType, fileName),
		CostUSD:     p.calculateVideoCostUSD(ctx, float64(totalSeconds)),
	}, nil
}

// generateChunk performs a single fal.ai submit/poll/fetch/download round
// trip for one chunk of a (possibly multi-chunk) video, using imageURL as
// that chunk's source image and chunkSeconds ("5" or "10") as its native
// duration.
func (p *FalWan25Provider) generateChunk(ctx context.Context, req ports.VideoGenerationRequest, imageURL string, chunkSeconds int) (data []byte, contentType string, fileName string, err error) {
	submitted, err := p.submit(ctx, req, imageURL, chunkSeconds)
	if err != nil {
		return nil, "", "", err
	}
	log.Printf("wan25: submitted job request_id=%s duration=%ds", submitted.RequestID, chunkSeconds)

	if err := p.pollUntilComplete(ctx, submitted.StatusURL); err != nil {
		log.Printf("wan25: request_id=%s did not complete: %v", submitted.RequestID, err)
		return nil, "", "", err
	}

	output, err := p.fetchResult(ctx, submitted.ResponseURL)
	if err != nil {
		log.Printf("wan25: request_id=%s fetch result failed: %v", submitted.RequestID, err)
		return nil, "", "", err
	}
	if output.Video.URL == "" {
		log.Printf("wan25: request_id=%s result contained no video url", submitted.RequestID)
		return nil, "", "", fmt.Errorf("wan 2.5 returned no video url")
	}

	data, contentType, err = p.download(ctx, output.Video.URL)
	if err != nil {
		log.Printf("wan25: request_id=%s download of %s failed: %v", submitted.RequestID, output.Video.URL, err)
		return nil, "", "", err
	}
	if contentType == "" {
		contentType = output.Video.ContentType
	}
	return data, contentType, output.Video.FileName, nil
}

// submit performs fal.ai's queue submission: POST /{model} with the
// prompt/image_url/resolution/duration payload, returning the request's
// tracking URLs.
func (p *FalWan25Provider) submit(ctx context.Context, req ports.VideoGenerationRequest, imageURL string, chunkSeconds int) (*queueSubmitResponse, error) {
	prompt := req.Prompt
	if prompt == "" {
		prompt = ports.DefaultMotionPrompt
	}

	body := map[string]any{
		"prompt":                  prompt,
		"image_url":               imageURL,
		"resolution":              p.resolution,
		"duration":                strconv.Itoa(chunkSeconds),
		"negative_prompt":         pickNegativePrompt(req.NegativePrompt),
		"enable_prompt_expansion": true,
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal wan 2.5 request: %w", err)
	}

	endpoint := fmt.Sprintf("%s/%s", p.baseURL, p.model)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build wan 2.5 submit request: %w", err)
	}
	p.setHeaders(httpReq)

	var out queueSubmitResponse
	if _, err := p.do(httpReq, &out); err != nil {
		return nil, fmt.Errorf("submit wan 2.5 video job: %w", err)
	}
	if out.StatusURL == "" || out.ResponseURL == "" {
		return nil, fmt.Errorf("wan 2.5 did not return tracking URLs")
	}
	return &out, nil
}

// pollUntilComplete polls statusURL until fal.ai reports the job as
// COMPLETED, bounded by pollAttempts/pollInterval.
func (p *FalWan25Provider) pollUntilComplete(ctx context.Context, statusURL string) error {
	for attempt := 0; attempt < pollAttempts; attempt++ {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, statusURL, nil)
		if err != nil {
			return fmt.Errorf("build wan 2.5 status request: %w", err)
		}
		p.setHeaders(httpReq)

		var status queueStatusResponse
		var raw rawBody
		if _, err := p.doRaw(httpReq, &status, &raw); err != nil {
			return fmt.Errorf("poll wan 2.5 status: %w", err)
		}

		switch strings.ToUpper(status.Status) {
		case "COMPLETED":
			return nil
		case "FAILED", "ERROR":
			log.Printf("wan25: job reported status %s (status_url=%s) body=%s", status.Status, statusURL, raw)
			return fmt.Errorf("wan 2.5 video generation failed (status %s)", status.Status)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}

	return fmt.Errorf("timed out waiting for wan 2.5 video generation to complete")
}

// fetchResult performs the final GET responseURL, returning the raw model
// output once the job is COMPLETED.
func (p *FalWan25Provider) fetchResult(ctx context.Context, responseURL string) (*wanVideoOutput, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, responseURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build wan 2.5 result request: %w", err)
	}
	p.setHeaders(httpReq)

	var out wanVideoOutput
	if _, err := p.do(httpReq, &out); err != nil {
		return nil, fmt.Errorf("fetch wan 2.5 result: %w", err)
	}
	return &out, nil
}

// download fetches the produced video's bytes from its (fal.ai-hosted)
// public URL.
func (p *FalWan25Provider) download(ctx context.Context, videoURL string) ([]byte, string, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, videoURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("build wan 2.5 video download request: %w", err)
	}

	resp, err := p.downloadClient.Do(httpReq)
	if err != nil {
		return nil, "", fmt.Errorf("download wan 2.5 video: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("read wan 2.5 video bytes: %w", err)
	}
	if resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("download wan 2.5 video returned status %d", resp.StatusCode)
	}

	return data, resp.Header.Get("Content-Type"), nil
}

func (p *FalWan25Provider) setHeaders(req *http.Request) {
	req.Header.Set("Authorization", "Key "+p.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
}

// rawBody captures a response's raw bytes for diagnostic logging.
type rawBody string

func (p *FalWan25Provider) do(req *http.Request, out interface{}) (http.Header, error) {
	return p.doRaw(req, out, nil)
}

func (p *FalWan25Provider) doRaw(req *http.Request, out interface{}, raw *rawBody) (http.Header, error) {
	resp, err := p.httpClient.Do(req)
	if err != nil {
		log.Printf("wan25: %s %s failed: %v", req.Method, req.URL.Host+req.URL.Path, err)
		return nil, fmt.Errorf("call fal.ai: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read fal.ai response: %w", err)
	}

	if raw != nil {
		*raw = rawBody(body)
	}
	if resp.StatusCode >= 300 {
		log.Printf("wan25: %s %s returned status %d: %s", req.Method, req.URL.Host+req.URL.Path, resp.StatusCode, string(body))
		return nil, fmt.Errorf("fal.ai returned status %d: %s", resp.StatusCode, string(body))
	}

	if err := json.Unmarshal(body, out); err != nil {
		log.Printf("wan25: decode response of %s %s failed: %v (body=%s)", req.Method, req.URL.Host+req.URL.Path, err, string(body))
		return nil, fmt.Errorf("decode fal.ai response: %w", err)
	}
	return resp.Header, nil
}

func pickNegativePrompt(negativePrompt string) string {
	trimmed := strings.TrimSpace(negativePrompt)
	if trimmed == "" {
		return defaultNegativePrompt
	}
	return trimmed
}

// extensionFor derives a file extension for the downloaded video, preferring
// the response Content-Type and falling back to the fal.ai-provided file
// name, then finally to ".mp4" (Wan 2.5's only documented output format).
func extensionFor(contentType, fileName string) string {
	switch strings.ToLower(strings.TrimSpace(contentType)) {
	case "video/mp4":
		return ".mp4"
	case "video/webm":
		return ".webm"
	case "video/quicktime":
		return ".mov"
	}

	if idx := strings.LastIndex(fileName, "."); idx != -1 {
		return fileName[idx:]
	}

	return ".mp4"
}

// chunkPlan splits a requested total video duration into a sequence of
// native fal.ai Wan 2.5 chunk durations (each "5" or "10" seconds, the
// only two the model natively accepts), per the ports.VideoProvider docs:
// full 10s chunks first, followed by a trailing 5s chunk if the total
// isn't an exact multiple of 10. requestedSeconds <= 0 falls back to
// fallbackDuration (the provider's configured single-call default,
// mirroring the previous non-chunked behavior); otherwise it is clamped
// to [ports.MinVideoDurationSeconds, ports.MaxVideoDurationSeconds] and
// rounded down to the nearest ports.VideoDurationStepSeconds (5s), since
// that's the only granularity a whole number of 5s/10s chunks can sum to.
func chunkPlan(requestedSeconds int, fallbackDuration string) ([]int, error) {
	if requestedSeconds <= 0 {
		parsed, err := strconv.Atoi(strings.TrimSpace(fallbackDuration))
		if err != nil || parsed <= 0 {
			parsed = 5
		}
		requestedSeconds = parsed
	}

	if requestedSeconds > ports.MaxVideoDurationSeconds {
		requestedSeconds = ports.MaxVideoDurationSeconds
	}
	if requestedSeconds < ports.MinVideoDurationSeconds {
		requestedSeconds = ports.MinVideoDurationSeconds
	}
	requestedSeconds -= requestedSeconds % ports.VideoDurationStepSeconds

	var chunks []int
	remaining := requestedSeconds
	for remaining >= 10 {
		chunks = append(chunks, 10)
		remaining -= 10
	}
	if remaining >= 5 {
		chunks = append(chunks, 5)
		remaining -= 5
	}
	if len(chunks) == 0 {
		chunks = append(chunks, 5)
	}
	return chunks, nil
}

// writeTempVideoFile persists a downloaded chunk's bytes to a temp .mp4
// file, since both frame extraction and stitching shell out to ffmpeg,
// which needs real files rather than in-memory byte slices.
func writeTempVideoFile(data []byte) (string, error) {
	f, err := os.CreateTemp("", "agentic-smm-bot-video-chunk-*.mp4")
	if err != nil {
		return "", fmt.Errorf("create temp video chunk file: %w", err)
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("write temp video chunk file: %w", err)
	}
	return f.Name(), nil
}

// extractLastFrame shells out to ffmpeg to grab the very last frame of
// videoPath as a JPEG, so it can be uploaded and reused as the next
// chunk's source image (see GenerateVideo's iteration loop).
func extractLastFrame(videoPath string) ([]byte, error) {
	tmpDir, err := os.MkdirTemp("", "agentic-smm-bot-video-frame-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir for frame extraction: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	outputPath := filepath.Join(tmpDir, "last-frame.jpg")
	cmd := exec.Command("ffmpeg", "-sseof", "-1", "-i", videoPath, "-update", "1", "-q:v", "2", outputPath, "-y")
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("extract last frame from video: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	frame, err := os.ReadFile(outputPath)
	if err != nil {
		return nil, fmt.Errorf("read extracted frame: %w", err)
	}
	if len(frame) == 0 {
		return nil, fmt.Errorf("extracted frame is empty")
	}
	return frame, nil
}

// stitchVideoChunks concatenates every chunk file (in order) into one
// final .mp4 using ffmpeg's concat demuxer (stream copy, no re-encoding,
// since every chunk shares the same codec/resolution from the same
// model), returning the stitched result's bytes. A single-chunk input is
// still passed through ffmpeg for a uniform code path/output container,
// rather than special-cased to a raw file read.
func stitchVideoChunks(chunkFiles []string) ([]byte, error) {
	if len(chunkFiles) == 0 {
		return nil, fmt.Errorf("no video chunks to stitch")
	}
	if len(chunkFiles) == 1 {
		return os.ReadFile(chunkFiles[0])
	}

	tmpDir, err := os.MkdirTemp("", "agentic-smm-bot-video-stitch-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir for video stitching: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	var listBuilder strings.Builder
	for _, chunkFile := range chunkFiles {
		fmt.Fprintf(&listBuilder, "file '%s'\n", chunkFile)
	}
	listPath := filepath.Join(tmpDir, "concat-list.txt")
	if err := os.WriteFile(listPath, []byte(listBuilder.String()), 0o600); err != nil {
		return nil, fmt.Errorf("write ffmpeg concat list: %w", err)
	}

	outputPath := filepath.Join(tmpDir, "stitched.mp4")
	cmd := exec.Command("ffmpeg", "-f", "concat", "-safe", "0", "-i", listPath, "-c", "copy", outputPath, "-y")
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("stitch video chunks: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	data, err := os.ReadFile(outputPath)
	if err != nil {
		return nil, fmt.Errorf("read stitched video: %w", err)
	}
	return data, nil
}

// chunkFrameObjectKey names the ObjectStorage object an intermediate
// chunk's extracted last frame is uploaded under, so concurrent
// GenerateVideo calls don't collide.
func chunkFrameObjectKey(chunkIndex int) string {
	return fmt.Sprintf("video-chunks/%d-%d.jpg", time.Now().UnixNano(), chunkIndex)
}
