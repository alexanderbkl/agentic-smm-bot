package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/videostore"
)

// Resumable uploads let the web app send a long video as a series of small
// requests. A single multipart POST of several hundred MB does not survive
// the trip: the Next.js /api/v1 rewrite only forwards the first 10 MB of a
// request body (and then the backend waits for the rest forever), CDNs cap
// request bodies, and one dropped mobile connection restarts the whole
// upload. Each chunk here is small enough for every hop and can be retried
// on its own.
const (
	// VideoUploadChunkBytes is the largest chunk accepted per request. It
	// stays below Next.js' 10 MB proxyClientMaxBodySize default.
	VideoUploadChunkBytes int64 = 8 << 20
	// MaxPendingVideoUploadsPerUser bounds the partial files one user can
	// leave on disk; starting another upload evicts the oldest.
	MaxPendingVideoUploadsPerUser = 3
	// VideoUploadTTL is how long an upload may sit idle before it is pruned.
	VideoUploadTTL = 24 * time.Hour
)

var (
	ErrVideoUploadNotFound = errors.New("video upload not found")
	// ErrVideoUploadOffset means the chunk does not continue the bytes the
	// server already has; the client should re-read received_bytes.
	ErrVideoUploadOffset = errors.New("chunk offset does not match the bytes received")
	// ErrVideoUploadBusy means another request is still writing this upload.
	ErrVideoUploadBusy       = errors.New("another request is still writing this upload")
	ErrVideoUploadChunkLarge = errors.New("chunk is larger than allowed")
	ErrVideoUploadIncomplete = errors.New("video upload is incomplete")
)

// VideoUpload is a resumable source upload in progress.
type VideoUpload struct {
	ID            string
	ClientID      *int64
	Filename      string
	SizeBytes     int64
	ReceivedBytes int64
	ChunkBytes    int64
	ShortsOptions domain.VideoShortsOptions
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func toVideoUpload(u *videostore.Upload) *VideoUpload {
	return &VideoUpload{
		ID:            u.ID,
		ClientID:      u.ClientID,
		Filename:      u.Filename,
		SizeBytes:     u.SizeBytes,
		ReceivedBytes: u.ReceivedBytes,
		ChunkBytes:    VideoUploadChunkBytes,
		ShortsOptions: domain.VideoShortsOptions{Length: u.ShortsLength, Count: u.ShortsCount}.Normalized(),
		CreatedAt:     u.CreatedAt,
		UpdatedAt:     u.UpdatedAt,
	}
}

// uploadLocks serialises writes to one upload without blocking: a second
// concurrent request gets ErrVideoUploadBusy instead of queueing behind a
// stalled one.
type uploadLocks struct {
	mu   sync.Mutex
	busy map[string]struct{}
}

func (l *uploadLocks) tryAcquire(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.busy[id]; ok {
		return false
	}
	if l.busy == nil {
		l.busy = map[string]struct{}{}
	}
	l.busy[id] = struct{}{}
	return true
}

func (l *uploadLocks) release(id string) {
	l.mu.Lock()
	delete(l.busy, id)
	l.mu.Unlock()
}

// StartUpload validates an upload up front (size, client, processing slot)
// so a doomed 1 GB transfer fails before the first byte is sent.
func (v *VideoStudio) StartUpload(ctx context.Context, userID int64, clientID *int64, filename string, size int64, opts domain.VideoShortsOptions) (*VideoUpload, error) {
	if size <= 0 {
		return nil, fmt.Errorf("%w: size_bytes must be positive", ErrInvalidInput)
	}
	opts, err := validShortsOptions(opts)
	if err != nil {
		return nil, err
	}
	if size > v.maxUploadBytes() {
		return nil, ErrVideoTooLarge
	}
	if err := v.checkCanUpload(ctx, userID, clientID); err != nil {
		return nil, err
	}
	filename = filepath.Base(strings.TrimSpace(filename))
	if filename == "" || filename == "." || filename == string(filepath.Separator) {
		filename = "video.mp4"
	}
	if len([]rune(filename)) > 255 {
		filename = string([]rune(filename)[:255])
	}

	v.evictPendingUploads(userID, MaxPendingVideoUploadsPerUser-1)

	upload := &videostore.Upload{
		UserID: userID, ClientID: clientID, Filename: filename, SizeBytes: size,
		ShortsLength: opts.Length, ShortsCount: opts.Count,
	}
	if err := v.store.CreateUpload(upload); err != nil {
		return nil, err
	}
	return toVideoUpload(upload), nil
}

// evictPendingUploads removes the user's least recently written uploads
// until at most keep remain.
func (v *VideoStudio) evictPendingUploads(userID int64, keep int) {
	all, err := v.store.ListUploads()
	if err != nil {
		log.Printf("video studio: list uploads: %v", err)
		return
	}
	var mine []videostore.Upload
	for _, u := range all {
		if u.UserID == userID {
			mine = append(mine, u)
		}
	}
	if len(mine) <= keep {
		return
	}
	sort.Slice(mine, func(i, j int) bool { return mine[i].UpdatedAt.Before(mine[j].UpdatedAt) })
	for _, u := range mine[:len(mine)-keep] {
		if !v.uploadLocks.tryAcquire(u.ID) {
			continue
		}
		_ = v.store.RemoveUpload(u.ID)
		v.uploadLocks.release(u.ID)
	}
}

func (v *VideoStudio) loadOwnedUpload(userID int64, uploadID string) (*videostore.Upload, error) {
	u, err := v.store.LoadUpload(uploadID)
	if errors.Is(err, videostore.ErrUploadNotFound) {
		return nil, ErrVideoUploadNotFound
	}
	if err != nil {
		return nil, err
	}
	if u.UserID != userID {
		return nil, ErrVideoUploadNotFound
	}
	return u, nil
}

// GetUpload reports how many bytes the server has, so a client can resume.
func (v *VideoStudio) GetUpload(_ context.Context, userID int64, uploadID string) (*VideoUpload, error) {
	u, err := v.loadOwnedUpload(userID, uploadID)
	if err != nil {
		return nil, err
	}
	return toVideoUpload(u), nil
}

// WriteUploadChunk stores r at offset. offset may rewind to re-send a chunk
// whose response was lost, but may not skip ahead of the received bytes.
func (v *VideoStudio) WriteUploadChunk(_ context.Context, userID int64, uploadID string, offset int64, r io.Reader) (*VideoUpload, error) {
	if !v.uploadLocks.tryAcquire(uploadID) {
		return nil, ErrVideoUploadBusy
	}
	defer v.uploadLocks.release(uploadID)

	u, err := v.loadOwnedUpload(userID, uploadID)
	if err != nil {
		return nil, err
	}
	if offset < 0 || offset > u.ReceivedBytes {
		return nil, ErrVideoUploadOffset
	}
	limit := min(VideoUploadChunkBytes, u.SizeBytes-offset)
	received, err := v.store.WriteUploadChunk(uploadID, offset, limit, r)
	if errors.Is(err, videostore.ErrChunkTooLarge) {
		return nil, ErrVideoUploadChunkLarge
	}
	if errors.Is(err, videostore.ErrUploadNotFound) {
		return nil, ErrVideoUploadNotFound
	}
	if err != nil {
		return nil, err
	}
	u.ReceivedBytes = received
	u.UpdatedAt = time.Now().UTC()
	return toVideoUpload(u), nil
}

// CompleteUpload turns a fully received upload into a queued project. On
// ErrVideoQueueFull the upload is kept so the client can retry later.
func (v *VideoStudio) CompleteUpload(ctx context.Context, userID int64, uploadID string) (*domain.VideoProject, error) {
	if !v.uploadLocks.tryAcquire(uploadID) {
		return nil, ErrVideoUploadBusy
	}
	defer v.uploadLocks.release(uploadID)

	u, err := v.loadOwnedUpload(userID, uploadID)
	if err != nil {
		return nil, err
	}
	if u.ReceivedBytes != u.SizeBytes {
		return nil, ErrVideoUploadIncomplete
	}
	if err := v.checkCanUpload(ctx, userID, u.ClientID); err != nil {
		return nil, err
	}
	dir, sourcePath, err := v.store.FinalizeUpload(uploadID)
	if err != nil {
		return nil, err
	}
	opts := domain.VideoShortsOptions{Length: u.ShortsLength, Count: u.ShortsCount}.Normalized()
	return v.createProjectFromSource(ctx, userID, u.ClientID, u.Filename, opts, dir, sourcePath, u.SizeBytes)
}

// CancelUpload discards an upload and its partial data.
func (v *VideoStudio) CancelUpload(_ context.Context, userID int64, uploadID string) error {
	if _, err := v.loadOwnedUpload(userID, uploadID); err != nil {
		return err
	}
	return v.store.RemoveUpload(uploadID)
}

// PruneStaleUploads deletes uploads that have not received data for maxAge.
func (v *VideoStudio) PruneStaleUploads(maxAge time.Duration) (int, error) {
	all, err := v.store.ListUploads()
	if err != nil {
		return 0, err
	}
	cutoff := time.Now().Add(-maxAge)
	removed := 0
	for _, u := range all {
		if u.UpdatedAt.After(cutoff) || !v.uploadLocks.tryAcquire(u.ID) {
			continue
		}
		if err := v.store.RemoveUpload(u.ID); err == nil {
			removed++
		}
		v.uploadLocks.release(u.ID)
	}
	return removed, nil
}
