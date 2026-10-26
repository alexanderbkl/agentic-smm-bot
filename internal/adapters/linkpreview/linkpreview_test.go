package linkpreview

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseHTMLPrefersOpenGraph(t *testing.T) {
	doc := `<html><head><title>Fallback</title>
<meta property="og:title" content="Big &amp; News">
<meta name="description" content="plain desc">
<meta content='OG desc' property='og:description'>
<meta property="og:site_name" content="Daily">
</head></html>`
	p := parseHTML(doc)
	if p.Title != "Big & News" || p.Description != "OG desc" || p.SiteName != "Daily" {
		t.Fatalf("unexpected preview: %+v", p)
	}
}

func TestParseHTMLFallsBackToTitleTag(t *testing.T) {
	p := parseHTML("<title>\n  Hello   world </title><meta name=\"description\" content=\"d\">")
	if p.Title != "Hello world" || p.Description != "d" {
		t.Fatalf("unexpected preview: %+v", p)
	}
}

func TestPreviewBlocksPrivateDestinations(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<title>secret</title>"))
	}))
	defer srv.Close()

	// The test server listens on 127.0.0.1 on a non-standard port.
	if _, err := New().Preview(context.Background(), srv.URL); !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("expected blocked destination, got %v", err)
	}
	for _, raw := range []string{"file:///etc/passwd", "ftp://example.com", "http://user:pw@example.com/", "http://example.com:8080/"} {
		if _, err := New().Preview(context.Background(), raw); !errors.Is(err, ErrBlockedDestination) {
			t.Fatalf("%s: expected blocked destination, got %v", raw, err)
		}
	}
}

func TestDialerBlocksLoopbackEvenOnAllowedPort(t *testing.T) {
	f := New()
	// Port 80 passes URL validation, so the dialer guard must reject it.
	_, err := f.Preview(context.Background(), "http://127.0.0.1/")
	if err == nil || !strings.Contains(err.Error(), ErrBlockedDestination.Error()) {
		t.Fatalf("expected dialer to block loopback, got %v", err)
	}
}

func TestPreviewFetchesWhenAllowed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<meta property="og:title" content="Trend"><meta property="og:description" content="Desc">`))
	}))
	defer srv.Close()

	f := newFetcher(func(net.IP) bool { return true })
	// Bypass the standard-port rule for the local test server.
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	resp, err := f.client.Do(req)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	resp.Body.Close()

	if isPublicIP(net.ParseIP("10.0.0.1")) || isPublicIP(net.ParseIP("169.254.169.254")) || isPublicIP(net.ParseIP("::1")) || isPublicIP(net.ParseIP("100.64.1.1")) {
		t.Fatal("private addresses must not be public")
	}
	if !isPublicIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("8.8.8.8 should be public")
	}
}
