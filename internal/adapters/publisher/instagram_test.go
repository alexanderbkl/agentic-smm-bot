package publisher

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

func TestInstagramAdapter_PublishPost_Success(t *testing.T) {
	accountID := "17841400000000000"
	accessToken := "test-token"

	var containerCreated, statusChecked, published bool

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/"+accountID+"/media"):
			containerCreated = true
			if err := r.ParseForm(); err != nil {
				t.Fatalf("parse form: %v", err)
			}
			if got := r.PostForm.Get("image_url"); got != "https://example.com/image.png" {
				t.Fatalf("unexpected image_url: %q", got)
			}
			if got := r.PostForm.Get("caption"); got != "hello world" {
				t.Fatalf("unexpected caption: %q", got)
			}
			w.Write([]byte(`{"id":"container_1"}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/container_1"):
			statusChecked = true
			w.Write([]byte(`{"status_code":"FINISHED","status":"ok"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/"+accountID+"/media_publish"):
			published = true
			if err := r.ParseForm(); err != nil {
				t.Fatalf("parse form: %v", err)
			}
			if got := r.PostForm.Get("creation_id"); got != "container_1" {
				t.Fatalf("unexpected creation_id: %q", got)
			}
			w.Write([]byte(`{"id":"published_media_1"}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer server.Close()

	adapter := &InstagramAdapter{httpClient: server.Client(), baseURL: server.URL}

	client := &domain.Client{InstagramAccountID: &accountID, InstagramAccessToken: &accessToken}
	mediaID, err := adapter.PublishPost(context.Background(), client, ports.PublishOptions{
		ImageURL: "https://example.com/image.png",
		Caption:  "hello world",
	})
	if err != nil {
		t.Fatalf("PublishPost: %v", err)
	}
	if mediaID != "published_media_1" {
		t.Fatalf("expected published media id, got %q", mediaID)
	}
	if !containerCreated || !statusChecked || !published {
		t.Fatalf("expected all three graph api steps to be called, got created=%v checked=%v published=%v", containerCreated, statusChecked, published)
	}
}

func TestInstagramAdapter_PublishPost_MissingCredentials(t *testing.T) {
	adapter := NewInstagramAdapter("")
	client := &domain.Client{}

	if _, err := adapter.PublishPost(context.Background(), client, ports.PublishOptions{ImageURL: "https://example.com/x.png"}); err == nil {
		t.Fatalf("expected error for missing instagram credentials")
	}
}

func TestInstagramAdapter_PublishPost_ContainerError(t *testing.T) {
	accountID := "17841400000000000"
	accessToken := "test-token"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/"+accountID+"/media"):
			w.Write([]byte(`{"id":"container_1"}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/container_1"):
			w.Write([]byte(`{"status_code":"ERROR","status":"failed"}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer server.Close()

	adapter := &InstagramAdapter{httpClient: server.Client(), baseURL: server.URL}
	client := &domain.Client{InstagramAccountID: &accountID, InstagramAccessToken: &accessToken}

	if _, err := adapter.PublishPost(context.Background(), client, ports.PublishOptions{ImageURL: "https://example.com/x.png"}); err == nil {
		t.Fatalf("expected error when container processing fails")
	}
}
