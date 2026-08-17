package image

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestEditImageSetsImageMimeTypeFromFileBytes(t *testing.T) {
	pngData := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	if got := http.DetectContentType(pngData); got != "image/png" {
		t.Fatalf("expected png detection, got %q", got)
	}

	var gotContentType string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			t.Fatalf("parse multipart form: %v", err)
		}
		files := r.MultipartForm.File["image"]
		if len(files) != 1 {
			t.Fatalf("expected exactly 1 image part, got %d", len(files))
		}
		gotContentType = files[0].Header.Get("Content-Type")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(fmt.Sprintf(`{"data":[{"b64_json":"%s"}]}`,
			base64.StdEncoding.EncodeToString([]byte("ok")))))
	}))
	defer server.Close()

	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse server url: %v", err)
	}

	provider := &DALLEProvider{
		httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			req.URL.Scheme = u.Scheme
			req.URL.Host = u.Host
			return http.DefaultTransport.RoundTrip(req)
		})},
		apiKey:    "test-key",
		editModel: "gpt-image-1",
		editSize:  "1024x1536",
	}

	_, err = provider.EditImage(context.Background(), ports.ImageEditRequest{
		Prompt: "make it brighter",
		Images: []ports.ImageInput{{Data: pngData, Filename: "image.png"}},
	})
	if err != nil {
		t.Fatalf("EditImage returned error: %v", err)
	}
	if gotContentType != "image/png" {
		t.Fatalf("expected multipart image part content type image/png, got %q", gotContentType)
	}
}
