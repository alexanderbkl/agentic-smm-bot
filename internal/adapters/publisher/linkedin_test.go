package publisher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

func linkedInClient() *domain.Client {
	urn, token := "urn:li:person:abc", "tok"
	return &domain.Client{ID: 1, LinkedInPersonURN: &urn, LinkedInAccessToken: &token}
}

type linkedInFake struct {
	mu        sync.Mutex
	posts     []map[string]any
	puts      map[string][]byte
	finalized map[string]any
	statuses  []string
	server    *httptest.Server
}

func newLinkedInFake(t *testing.T, videoSize int) *linkedInFake {
	t.Helper()
	f := &linkedInFake{puts: map[string][]byte{}, statuses: []string{"PROCESSING", "AVAILABLE"}}
	mux := http.NewServeMux()
	checkHeaders := func(r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get("LinkedIn-Version") != "202610" {
			t.Errorf("bad headers on %s: %v", r.URL.Path, r.Header)
		}
	}
	mux.HandleFunc("/media/image.png", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("PNGDATA")) })
	mux.HandleFunc("/media/video.mp4", func(w http.ResponseWriter, r *http.Request) {
		w.Write(bytes.Repeat([]byte("v"), videoSize))
	})
	mux.HandleFunc("/rest/images", func(w http.ResponseWriter, r *http.Request) {
		checkHeaders(r)
		fmt.Fprintf(w, `{"value":{"uploadUrl":"%s/upload/img","image":"urn:li:image:I1"}}`, f.server.URL)
	})
	mux.HandleFunc("/rest/videos", func(w http.ResponseWriter, r *http.Request) {
		checkHeaders(r)
		var body map[string]map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Query().Get("action") {
		case "initializeUpload":
			size := int(body["initializeUploadRequest"]["fileSizeBytes"].(float64))
			if size != videoSize {
				t.Errorf("fileSizeBytes = %d, want %d", size, videoSize)
			}
			var parts []string
			for i, first := 0, 0; first < size; i, first = i+1, first+4<<20 {
				last := min(first+4<<20, size) - 1
				parts = append(parts, fmt.Sprintf(`{"uploadUrl":"%s/upload/part%d","firstByte":%d,"lastByte":%d}`, f.server.URL, i, first, last))
			}
			fmt.Fprintf(w, `{"value":{"video":"urn:li:video:V1","uploadToken":"utok","uploadInstructions":[%s]}}`, strings.Join(parts, ","))
		case "finalizeUpload":
			f.mu.Lock()
			f.finalized = body["finalizeUploadRequest"]
			f.mu.Unlock()
		default:
			t.Errorf("unexpected action %q", r.URL.RawQuery)
		}
	})
	mux.HandleFunc("/rest/videos/", func(w http.ResponseWriter, r *http.Request) {
		checkHeaders(r)
		f.mu.Lock()
		s := f.statuses[0]
		if len(f.statuses) > 1 {
			f.statuses = f.statuses[1:]
		}
		f.mu.Unlock()
		fmt.Fprintf(w, `{"status":%q}`, s)
	})
	mux.HandleFunc("/upload/", func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.puts[r.URL.Path] = data
		f.mu.Unlock()
		w.Header().Set("ETag", "etag-"+strings.TrimPrefix(r.URL.Path, "/upload/"))
	})
	mux.HandleFunc("/rest/posts", func(w http.ResponseWriter, r *http.Request) {
		checkHeaders(r)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.posts = append(f.posts, body)
		f.mu.Unlock()
		w.Header().Set("x-restli-id", "urn:li:share:P1")
		w.WriteHeader(http.StatusCreated)
	})
	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	return f
}

func (f *linkedInFake) adapter() *LinkedInAdapter {
	a := NewLinkedInAdapter("")
	a.baseURL = f.server.URL + "/rest"
	a.pollInterval = time.Millisecond
	return a
}

func TestLinkedInAdapter_TextOnly(t *testing.T) {
	f := newLinkedInFake(t, 0)
	id, err := f.adapter().PublishPost(context.Background(), linkedInClient(), ports.PublishOptions{Caption: "Hello (world) #go"})
	if err != nil || id != "urn:li:share:P1" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	p := f.posts[0]
	if p["author"] != "urn:li:person:abc" || p["visibility"] != "PUBLIC" || p["lifecycleState"] != "PUBLISHED" {
		t.Fatalf("unexpected post %v", p)
	}
	if p["commentary"] != `Hello \(world\) #go` {
		t.Fatalf("commentary = %q", p["commentary"])
	}
	if _, ok := p["content"]; ok {
		t.Fatal("text-only post must not carry content")
	}
}

func TestLinkedInAdapter_Image(t *testing.T) {
	f := newLinkedInFake(t, 0)
	_, err := f.adapter().PublishPost(context.Background(), linkedInClient(), ports.PublishOptions{ImageURL: f.server.URL + "/media/image.png", Caption: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if string(f.puts["/upload/img"]) != "PNGDATA" {
		t.Fatalf("uploaded %q", f.puts["/upload/img"])
	}
	media := f.posts[0]["content"].(map[string]any)["media"].(map[string]any)
	if media["id"] != "urn:li:image:I1" {
		t.Fatalf("media = %v", media)
	}
}

func TestLinkedInAdapter_VideoMultipart(t *testing.T) {
	size := 9 << 20 // 3 parts: 4MiB, 4MiB, 1MiB
	f := newLinkedInFake(t, size)
	_, err := f.adapter().PublishPost(context.Background(), linkedInClient(), ports.PublishOptions{VideoURL: f.server.URL + "/media/video.mp4", Caption: "vid"})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.puts["/upload/part0"]) != 4<<20 || len(f.puts["/upload/part1"]) != 4<<20 || len(f.puts["/upload/part2"]) != 1<<20 {
		t.Fatalf("part sizes %d/%d/%d", len(f.puts["/upload/part0"]), len(f.puts["/upload/part1"]), len(f.puts["/upload/part2"]))
	}
	fin := f.finalized
	ids := fin["uploadedPartIds"].([]any)
	if fin["video"] != "urn:li:video:V1" || fin["uploadToken"] != "utok" || len(ids) != 3 || ids[0] != "etag-part0" || ids[2] != "etag-part2" {
		t.Fatalf("finalize = %v", fin)
	}
	if len(f.statuses) != 1 {
		t.Fatal("expected video status to be polled until AVAILABLE")
	}
	media := f.posts[0]["content"].(map[string]any)["media"].(map[string]any)
	if media["id"] != "urn:li:video:V1" {
		t.Fatalf("media = %v", media)
	}
}

func TestLinkedInAdapter_VideoProcessingFailed(t *testing.T) {
	f := newLinkedInFake(t, 1024)
	f.statuses = []string{"PROCESSING_FAILED"}
	_, err := f.adapter().PublishPost(context.Background(), linkedInClient(), ports.PublishOptions{VideoURL: f.server.URL + "/media/video.mp4", Caption: "vid"})
	if err == nil || len(f.posts) != 0 {
		t.Fatalf("err=%v posts=%d", err, len(f.posts))
	}
}

func TestLinkedInAdapter_ExpiredToken(t *testing.T) {
	a := NewLinkedInAdapter("")
	c := linkedInClient()
	past := time.Now().Add(-time.Hour)
	c.LinkedInTokenExpiresAt = &past
	if _, err := a.PublishPost(context.Background(), c, ports.PublishOptions{Caption: "x"}); !errors.Is(err, ports.ErrPublisherAuthExpired) {
		t.Fatalf("err = %v", err)
	}
}

func TestLinkedInAdapter_UnauthorizedMapsToAuthExpired(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"status":401}`))
	}))
	defer srv.Close()
	a := NewLinkedInAdapter("")
	a.baseURL = srv.URL
	if _, err := a.PublishPost(context.Background(), linkedInClient(), ports.PublishOptions{Caption: "x"}); !errors.Is(err, ports.ErrPublisherAuthExpired) {
		t.Fatalf("err = %v", err)
	}
}

func TestLinkedInAdapter_MissingCredentialsAndEmptyPost(t *testing.T) {
	a := NewLinkedInAdapter("")
	if _, err := a.PublishPost(context.Background(), &domain.Client{}, ports.PublishOptions{Caption: "x"}); err == nil {
		t.Fatal("expected missing credentials error")
	}
	f := newLinkedInFake(t, 0)
	if _, err := f.adapter().PublishPost(context.Background(), linkedInClient(), ports.PublishOptions{Caption: "  "}); err == nil {
		t.Fatal("expected error for empty post")
	}
}

func TestEscapeLinkedInCommentary(t *testing.T) {
	got := escapeLinkedInCommentary("a_b *c* (d) [e] {f} <g> @h ~i | \\ #tag é")
	want := `a\_b \*c\* \(d\) \[e\] \{f\} \<g\> \@h \~i \| \\ #tag é`
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
