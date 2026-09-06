package publisher

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

func TestTikTokAdapter_PublishPost_Success(t *testing.T) {
	openID := "open-id-123"
	accessToken := "test-token"

	var inited, statusChecked bool
	pollCount := 0

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/post/publish/video/init/"):
			inited = true
			if got := r.Header.Get("Authorization"); got != "Bearer "+accessToken {
				t.Fatalf("unexpected authorization header: %q", got)
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode init body: %v", err)
			}
			sourceInfo := body["source_info"].(map[string]any)
			if got := sourceInfo["video_url"]; got != "https://example.com/video.mp4" {
				t.Fatalf("unexpected video_url: %v", got)
			}
			postInfo := body["post_info"].(map[string]any)
			if got := postInfo["title"]; got != "hello tiktok" {
				t.Fatalf("unexpected title: %v", got)
			}
			w.Write([]byte(`{"data":{"publish_id":"publish_1"},"error":{"code":"ok"}}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/post/publish/status/fetch/"):
			statusChecked = true
			pollCount++
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), "publish_1") {
				t.Fatalf("expected publish_id in status body, got %s", string(body))
			}
			if pollCount < 2 {
				w.Write([]byte(`{"data":{"status":"PROCESSING_DOWNLOAD"},"error":{"code":"ok"}}`))
				return
			}
			w.Write([]byte(`{"data":{"status":"PUBLISH_COMPLETE"},"error":{"code":"ok"}}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer server.Close()

	adapter := &TikTokAdapter{httpClient: server.Client(), baseURL: server.URL}
	adapter.httpClient.Timeout = 0

	client := &domain.Client{TikTokOpenID: &openID, TikTokAccessToken: &accessToken}
	publishID, err := adapter.PublishPost(context.Background(), client, ports.PublishOptions{
		VideoURL: "https://example.com/video.mp4",
		Caption:  "hello tiktok",
	})
	if err != nil {
		t.Fatalf("PublishPost: %v", err)
	}
	if publishID != "publish_1" {
		t.Fatalf("expected publish id, got %q", publishID)
	}
	if !inited || !statusChecked {
		t.Fatalf("expected init and status steps to be called, got inited=%v statusChecked=%v", inited, statusChecked)
	}
}

func TestTikTokAdapter_PublishPost_MissingCredentials(t *testing.T) {
	adapter := NewTikTokAdapter()
	_, err := adapter.PublishPost(context.Background(), &domain.Client{}, ports.PublishOptions{VideoURL: "https://example.com/video.mp4"})
	if err == nil {
		t.Fatal("expected error for missing tiktok credentials")
	}
}

func TestTikTokAdapter_PublishPost_RequiresVideoURL(t *testing.T) {
	openID := "open-id-123"
	accessToken := "test-token"
	adapter := NewTikTokAdapter()
	client := &domain.Client{TikTokOpenID: &openID, TikTokAccessToken: &accessToken}
	_, err := adapter.PublishPost(context.Background(), client, ports.PublishOptions{ImageURL: "https://example.com/image.png"})
	if err == nil {
		t.Fatal("expected error when no video url is provided")
	}
}

func TestTikTokAdapter_PublishPost_FailedProcessing(t *testing.T) {
	openID := "open-id-123"
	accessToken := "test-token"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/post/publish/video/init/"):
			w.Write([]byte(`{"data":{"publish_id":"publish_1"},"error":{"code":"ok"}}`))
		case strings.HasSuffix(r.URL.Path, "/post/publish/status/fetch/"):
			w.Write([]byte(`{"data":{"status":"FAILED","fail_reason":"video_download_failed"},"error":{"code":"ok"}}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer server.Close()

	adapter := &TikTokAdapter{httpClient: server.Client(), baseURL: server.URL}
	client := &domain.Client{TikTokOpenID: &openID, TikTokAccessToken: &accessToken}
	_, err := adapter.PublishPost(context.Background(), client, ports.PublishOptions{VideoURL: "https://example.com/video.mp4"})
	if err == nil {
		t.Fatal("expected error for failed tiktok processing")
	}
}
