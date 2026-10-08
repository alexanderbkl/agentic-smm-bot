package video

import (
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// chunkGenerator renders one clip of `seconds` seconds from imageURL.
type chunkGenerator func(ctx context.Context, imageURL string, seconds int) (data []byte, contentType, fileName string, err error)

// normalizeDuration resolves the user-requested total duration: zero or
// negative falls back to fallbackDuration (default 5s), then it is clamped
// to [ports.MinVideoDurationSeconds, ports.MaxVideoDurationSeconds] (the
// 30s overall cap applying to every backend) and rounded down to
// ports.VideoDurationStepSeconds.
func normalizeDuration(requestedSeconds int, fallbackDuration string) int {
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
	return requestedSeconds - requestedSeconds%ports.VideoDurationStepSeconds
}

// splitByMaxChunk splits total seconds into chunks no longer than
// maxChunk (full chunks first, remainder last). A backend with no
// per-request limit can pass maxChunk <= 0 to get a single chunk.
func splitByMaxChunk(total, maxChunk int) []int {
	if maxChunk <= 0 || total <= maxChunk {
		return []int{total}
	}
	var chunks []int
	for remaining := total; remaining > 0; remaining -= maxChunk {
		if remaining < maxChunk {
			chunks = append(chunks, remaining)
			break
		}
		chunks = append(chunks, maxChunk)
	}
	return chunks
}

// generateChunked renders every chunk in order, feeding each chunk's
// extracted last frame (uploaded via storage) as the next chunk's source
// image, then stitches the chunks with ffmpeg. storage is only required
// when len(chunks) > 1.
func generateChunked(ctx context.Context, name string, storage ports.ObjectStorage, imageURL string, chunks []int, gen chunkGenerator) (data []byte, contentType, fileName string, err error) {
	if len(chunks) > 1 && storage == nil {
		return nil, "", "", fmt.Errorf("video durations needing more than one chunk require ports.ObjectStorage to be configured (to publish intermediate chunk frames)")
	}

	var chunkFiles []string
	defer func() {
		for _, f := range chunkFiles {
			_ = os.Remove(f)
		}
	}()

	for i, seconds := range chunks {
		chunk, ct, fn, err := gen(ctx, imageURL, seconds)
		if err != nil {
			log.Printf("%s: chunk %d/%d (%ds) generation failed: %v", name, i+1, len(chunks), seconds, err)
			return nil, "", "", fmt.Errorf("generate chunk %d/%d: %w", i+1, len(chunks), err)
		}
		log.Printf("%s: chunk %d/%d (%ds) downloaded (%d bytes, content-type=%q)", name, i+1, len(chunks), seconds, len(chunk), ct)
		contentType, fileName = ct, fn

		chunkPath, err := writeTempVideoFile(chunk)
		if err != nil {
			return nil, "", "", err
		}
		chunkFiles = append(chunkFiles, chunkPath)

		if i < len(chunks)-1 {
			frame, err := extractLastFrame(chunkPath)
			if err != nil {
				return nil, "", "", fmt.Errorf("extract last frame from chunk %d: %w", i+1, err)
			}
			imageURL, err = storage.UploadPublic(ctx, chunkFrameObjectKey(i), frame, "image/jpeg")
			if err != nil {
				return nil, "", "", fmt.Errorf("upload chunk %d frame: %w", i+1, err)
			}
		}
	}

	data, err = stitchVideoChunks(chunkFiles)
	if err != nil {
		return nil, "", "", err
	}
	return data, contentType, fileName, nil
}

func sumSeconds(chunks []int) int {
	total := 0
	for _, c := range chunks {
		total += c
	}
	return total
}
