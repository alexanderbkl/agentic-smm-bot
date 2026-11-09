package image

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

func TestGeminiProviderGenerateAndEdit(t *testing.T) {
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "k" {
			t.Errorf("missing api key header")
		}
		buf := make([]byte, 1<<16)
		n, _ := r.Body.Read(buf)
		gotBody = string(buf[:n])
		w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"},{"inlineData":{"mimeType":"image/png","data":"` +
			base64.StdEncoding.EncodeToString([]byte("PNGDATA")) + `"}}]}}]}`))
	}))
	defer srv.Close()

	p := &GeminiProvider{httpClient: srv.Client(), apiKey: "k", model: "m", baseURL: srv.URL + "/%s"}

	asset, err := p.GenerateImage(context.Background(), ports.ImageGenerationRequest{Prompt: "a cat"})
	if err != nil {
		t.Fatal(err)
	}
	if string(asset.Data) != "PNGDATA" || asset.Extension != ".png" || asset.CostUSD == nil || *asset.CostUSD != geminiImageCostUSD {
		t.Fatalf("unexpected asset: %+v", asset)
	}

	if _, err := p.EditImage(context.Background(), ports.ImageEditRequest{Prompt: "edit", Images: []ports.ImageInput{{Data: []byte("x"), Filename: "a.png"}}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotBody, "inline_data") {
		t.Fatalf("edit request should carry the source image, got %s", gotBody)
	}
	if _, err := p.EditImage(context.Background(), ports.ImageEditRequest{Prompt: "edit"}); err == nil {
		t.Fatal("expected error without source images")
	}
}
