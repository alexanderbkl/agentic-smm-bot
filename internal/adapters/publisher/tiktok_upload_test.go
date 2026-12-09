package publisher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// Publishing used to fail with 403 url_ownership_unverified because the clip is
// served from object storage, which TikTok will never verify. FILE_UPLOAD sends
// the bytes to the upload URL instead.
func TestTikTokPublishesByDirectUpload(t *testing.T) {
	var (
		initBody  map[string]any
		putSizes  []int
		putRanges []string
	)
	upload := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("upload method = %s", r.Method)
		}
		body, _ := io.ReadAll(r.Body)
		putSizes = append(putSizes, len(body))
		putRanges = append(putRanges, r.Header.Get("Content-Range"))
		w.WriteHeader(http.StatusCreated)
	}))
	defer upload.Close()

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/post/publish/video/init/"):
			_ = json.NewDecoder(r.Body).Decode(&initBody)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":  map[string]any{"publish_id": "pub-1", "upload_url": upload.URL + "/upload"},
				"error": map[string]any{"code": "ok"},
			})
		case strings.HasSuffix(r.URL.Path, "/post/publish/status/fetch/"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":  map[string]any{"status": "PUBLISH_COMPLETE"},
				"error": map[string]any{"code": "ok"},
			})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer api.Close()

	adapter := NewTikTokAdapter()
	adapter.baseURL = api.URL

	client := &domain.Client{}
	openID, token := "open-1", "token-1"
	client.TikTokOpenID = &openID
	client.TikTokAccessToken = &token

	video := []byte(strings.Repeat("v", 1024))
	id, err := adapter.PublishPost(context.Background(), client, ports.PublishOptions{
		VideoURL:  "https://objects.example/clip.mp4",
		VideoData: video,
		Caption:   "hello tiktok",
	})
	if err != nil {
		t.Fatalf("PublishPost: %v", err)
	}
	if id != "pub-1" {
		t.Fatalf("publish id = %q", id)
	}

	source, _ := initBody["source_info"].(map[string]any)
	if source["source"] != "FILE_UPLOAD" {
		t.Fatalf("source = %v, want FILE_UPLOAD", source["source"])
	}
	if got, _ := source["video_size"].(float64); int(got) != len(video) {
		t.Fatalf("video_size = %v, want %d", source["video_size"], len(video))
	}
	if got, _ := source["total_chunk_count"].(float64); int(got) != 1 {
		t.Fatalf("total_chunk_count = %v, want 1", source["total_chunk_count"])
	}
	if len(putSizes) != 1 || putSizes[0] != len(video) {
		t.Fatalf("uploaded chunks = %v, want one of %d bytes", putSizes, len(video))
	}
	if want := fmt.Sprintf("bytes 0-%d/%d", len(video)-1, len(video)); putRanges[0] != want {
		t.Fatalf("content-range = %q, want %q", putRanges[0], want)
	}
}

func TestTikTokUploadPlanChunksLargeVideos(t *testing.T) {
	if size, chunks := tiktokUploadPlan(3 << 20); chunks != 1 || size != 3<<20 {
		t.Fatalf("small video: chunk_size=%d chunks=%d", size, chunks)
	}
	if size, chunks := tiktokUploadPlan(64 << 20); chunks != 1 || size != 64<<20 {
		t.Fatalf("64MB video: chunk_size=%d chunks=%d", size, chunks)
	}
	size, chunks := tiktokUploadPlan(200 << 20)
	if chunks != 20 || size != tiktokMultiChunkSize {
		t.Fatalf("200MB video: chunk_size=%d chunks=%d", size, chunks)
	}
}

// Without bytes the adapter keeps the old PULL_FROM_URL path, so a caller that
// cannot read the file still gets a clear TikTok error instead of silence.
func TestTikTokFallsBackToPullFromURL(t *testing.T) {
	var body map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"code": "url_ownership_unverified", "message": "verify the domain"},
		})
	}))
	defer api.Close()

	adapter := NewTikTokAdapter()
	adapter.baseURL = api.URL
	client := &domain.Client{}
	openID, token := "o", "t"
	client.TikTokOpenID = &openID
	client.TikTokAccessToken = &token

	_, err := adapter.PublishPost(context.Background(), client, ports.PublishOptions{
		VideoURL: "https://objects.example/clip.mp4", Caption: "x",
	})
	if err == nil || !strings.Contains(err.Error(), "url_ownership_unverified") {
		t.Fatalf("expected the TikTok error to surface, got %v", err)
	}
	source, _ := body["source_info"].(map[string]any)
	if source["source"] != "PULL_FROM_URL" {
		t.Fatalf("source = %v, want PULL_FROM_URL", source["source"])
	}
}

// An unaudited app is refused for public posting; the adapter must publish
// privately instead of failing the user's request.
func TestTikTokFallsBackToPrivateWhenPrivacyRejected(t *testing.T) {
	var levels []string
	upload := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))
	defer upload.Close()

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if strings.HasSuffix(r.URL.Path, "/post/publish/video/init/") {
			info, _ := body["post_info"].(map[string]any)
			level, _ := info["privacy_level"].(string)
			levels = append(levels, level)
			if level != "SELF_ONLY" {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error": map[string]any{
						"code":    "unaudited_client_can_only_post_to_private_accounts",
						"message": "privacy_level must be SELF_ONLY",
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":  map[string]any{"publish_id": "pub-2", "upload_url": upload.URL + "/u"},
				"error": map[string]any{"code": "ok"},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data":  map[string]any{"status": "PUBLISH_COMPLETE"},
			"error": map[string]any{"code": "ok"},
		})
	}))
	defer api.Close()

	adapter := NewTikTokAdapter()
	adapter.baseURL = api.URL
	client := &domain.Client{}
	openID, token := "o", "t"
	client.TikTokOpenID = &openID
	client.TikTokAccessToken = &token

	id, err := adapter.PublishPost(context.Background(), client, ports.PublishOptions{
		VideoData: []byte("video"), Caption: "x",
	})
	// The fallback succeeds, but the caller must be told the post is private:
	// silently reporting success made users believe a post only they can see
	// was public.
	var private *ports.PrivateVisibilityError
	if !errors.As(err, &private) {
		t.Fatalf("PublishPost should fall back to SELF_ONLY and report it, got %v", err)
	}
	if private.Visibility != "SELF_ONLY" {
		t.Fatalf("visibility = %q, want SELF_ONLY", private.Visibility)
	}
	if id != "pub-2" {
		t.Fatalf("publish id = %q", id)
	}
	// The adapter's default level must survive the fallback: it used to be
	// overwritten in place, so every later client published privately too.
	if got := adapter.privacyLevel; got != "PUBLIC_TO_EVERYONE" {
		t.Fatalf("adapter privacyLevel mutated to %q", got)
	}
	if len(levels) != 2 || levels[0] == "SELF_ONLY" || levels[1] != "SELF_ONLY" {
		t.Fatalf("privacy levels attempted = %v, want [public, SELF_ONLY]", levels)
	}
}

// A business error must surface as a typed error so the bot can explain it.
func TestTikTokErrorsCarryTheCode(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{
				"code":    "unaudited_client_can_only_post_to_private_accounts",
				"message": "Please review our integration guidelines",
			},
		})
	}))
	defer api.Close()

	adapter := NewTikTokAdapter()
	adapter.baseURL = api.URL
	client := &domain.Client{}
	openID, token := "o", "t"
	client.TikTokOpenID = &openID
	client.TikTokAccessToken = &token

	_, err := adapter.PublishPost(context.Background(), client, ports.PublishOptions{
		VideoData: []byte("v"), Caption: "x",
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !IsTikTokCode(err, TikTokErrUnauditedClient) {
		t.Fatalf("error does not carry the TikTok code: %v", err)
	}
}
