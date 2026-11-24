package application

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/videostore"
)

func newUploadTestStudio(t *testing.T) (*VideoStudio, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := videostore.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	return NewVideoStudio(newFakeVideoProjectRepository(), nil, fakeVideoProcessor{}, nil, &fakeVideoJobEnqueuer{}, store), dir
}

func ageUpload(t *testing.T, baseDir, id string, age time.Duration) {
	t.Helper()
	old := time.Now().Add(-age)
	if err := os.Chtimes(filepath.Join(baseDir, "uploads", id, "data"), old, old); err != nil {
		t.Fatal(err)
	}
}

func TestStartUploadEvictsTheOldestPendingUpload(t *testing.T) {
	ctx := context.Background()
	studio, baseDir := newUploadTestStudio(t)

	var ids []string
	for i := 0; i < MaxPendingVideoUploadsPerUser; i++ {
		u, err := studio.StartUpload(ctx, 1, nil, "clip.mp4", 10, domain.VideoShortsOptions{})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, u.ID)
	}
	ageUpload(t, baseDir, ids[0], time.Hour)
	other, err := studio.StartUpload(ctx, 2, nil, "clip.mp4", 10, domain.VideoShortsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ageUpload(t, baseDir, other.ID, 2*time.Hour)

	if _, err := studio.StartUpload(ctx, 1, nil, "clip.mp4", 10, domain.VideoShortsOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := studio.GetUpload(ctx, 1, ids[0]); !errors.Is(err, ErrVideoUploadNotFound) {
		t.Fatalf("oldest upload should be evicted, got %v", err)
	}
	for _, id := range ids[1:] {
		if _, err := studio.GetUpload(ctx, 1, id); err != nil {
			t.Fatalf("upload %s should remain: %v", id, err)
		}
	}
	if _, err := studio.GetUpload(ctx, 2, other.ID); err != nil {
		t.Fatalf("another user's upload must not be evicted: %v", err)
	}
}

func TestPruneStaleUploadsRemovesOnlyIdleUploads(t *testing.T) {
	ctx := context.Background()
	studio, baseDir := newUploadTestStudio(t)
	stale, err := studio.StartUpload(ctx, 1, nil, "old.mp4", 10, domain.VideoShortsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := studio.StartUpload(ctx, 1, nil, "new.mp4", 10, domain.VideoShortsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ageUpload(t, baseDir, stale.ID, VideoUploadTTL+time.Hour)

	removed, err := studio.PruneStaleUploads(VideoUploadTTL)
	if err != nil || removed != 1 {
		t.Fatalf("PruneStaleUploads = %d, %v; want 1", removed, err)
	}
	if _, err := studio.GetUpload(ctx, 1, stale.ID); !errors.Is(err, ErrVideoUploadNotFound) {
		t.Fatalf("stale upload should be pruned, got %v", err)
	}
	if _, err := studio.GetUpload(ctx, 1, fresh.ID); err != nil {
		t.Fatalf("fresh upload should remain: %v", err)
	}
}

// A retried chunk must not interleave with a request that is still writing
// the same upload (e.g. a slow original the client already gave up on).
func TestWriteUploadChunkRejectsConcurrentWrites(t *testing.T) {
	ctx := context.Background()
	studio, _ := newUploadTestStudio(t)
	u, err := studio.StartUpload(ctx, 1, nil, "clip.mp4", 10, domain.VideoShortsOptions{})
	if err != nil {
		t.Fatal(err)
	}

	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		_, err := studio.WriteUploadChunk(ctx, 1, u.ID, 0, pr)
		done <- err
	}()
	if _, err := pw.Write([]byte("12345")); err != nil {
		t.Fatal(err)
	}

	if _, err := studio.WriteUploadChunk(ctx, 1, u.ID, 0, strings.NewReader("abcde")); !errors.Is(err, ErrVideoUploadBusy) {
		t.Fatalf("concurrent write error = %v, want ErrVideoUploadBusy", err)
	}
	_ = pw.Close()
	if err := <-done; err != nil {
		t.Fatalf("first write: %v", err)
	}
	got, err := studio.GetUpload(ctx, 1, u.ID)
	if err != nil || got.ReceivedBytes != 5 {
		t.Fatalf("received = %+v, %v; want 5 bytes", got, err)
	}
}

// Shorts options chosen when an upload starts must survive the manifest
// round-trip so CompleteUpload can pass them to the project.
func TestStartUploadStoresShortsOptions(t *testing.T) {
	ctx := context.Background()
	studio, _ := newUploadTestStudio(t)
	opts := domain.VideoShortsOptions{Length: domain.ShortsLength1mTo2m, Count: 3}
	u, err := studio.StartUpload(ctx, 1, nil, "clip.mp4", 10, opts)
	if err != nil {
		t.Fatal(err)
	}
	got, err := studio.GetUpload(ctx, 1, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ShortsOptions != opts {
		t.Fatalf("shorts options = %+v, want %+v", got.ShortsOptions, opts)
	}

	bad := domain.VideoShortsOptions{Length: "10m", Count: 1}
	if _, err := studio.StartUpload(ctx, 1, nil, "clip.mp4", 10, bad); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid options error = %v, want ErrInvalidInput", err)
	}
}
