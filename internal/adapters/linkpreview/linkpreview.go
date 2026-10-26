// Package linkpreview implements ports.LinkPreviewer with an SSRF-safe
// HTTP client: only http(s) URLs on standard ports are fetched, every
// resolved IP address (including after redirects) must be publicly
// routable, and response size and time are bounded.
package linkpreview

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

const (
	maxBodyBytes  = 512 << 10
	maxRedirects  = 3
	fetchTimeout  = 6 * time.Second
	maxFieldRunes = 500
)

// ErrBlockedDestination is returned for URLs that resolve to a
// non-public address or use a disallowed scheme/port.
var ErrBlockedDestination = errors.New("linkpreview: destination not allowed")

// Fetcher is the default ports.LinkPreviewer.
type Fetcher struct {
	client *http.Client
}

var _ ports.LinkPreviewer = (*Fetcher)(nil)

// New returns a Fetcher with SSRF protections enabled.
func New() *Fetcher {
	return newFetcher(isPublicIP)
}

func newFetcher(allowIP func(net.IP) bool) *Fetcher {
	dialer := &net.Dialer{
		Timeout: fetchTimeout,
		// Control runs after DNS resolution for every connection attempt,
		// so it also covers redirects and DNS rebinding.
		Control: func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || !allowIP(ip) {
				return ErrBlockedDestination
			}
			return nil
		},
	}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   fetchTimeout,
		ResponseHeaderTimeout: fetchTimeout,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
	}
	return &Fetcher{client: &http.Client{
		Timeout:   fetchTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("linkpreview: too many redirects")
			}
			return validateURL(req.URL)
		},
	}}
}

func validateURL(u *url.URL) error {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return ErrBlockedDestination
	}
	if p := u.Port(); p != "" && p != "80" && p != "443" {
		return ErrBlockedDestination
	}
	return nil
}

func isPublicIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		// 100.64.0.0/10 (CGNAT), 0.0.0.0/8, 192.0.0.0/24, 198.18.0.0/15, 240.0.0.0/4.
		switch {
		case ip4[0] == 0, ip4[0] >= 240,
			ip4[0] == 100 && ip4[1]&0xc0 == 64,
			ip4[0] == 192 && ip4[1] == 0 && ip4[2] == 0,
			ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19):
			return false
		}
		return true
	}
	// IPv6 unique local (fc00::/7) is covered by IsPrivate; block NAT64 and
	// IPv4-mapped forms that could hide private targets.
	if len(ip) == net.IPv6len && ip[0] == 0x00 && ip[1] == 0x64 && ip[2] == 0xff && ip[3] == 0x9b {
		return false
	}
	return true
}

// Preview implements ports.LinkPreviewer.
func (f *Fetcher) Preview(ctx context.Context, rawURL string) (*ports.LinkPreview, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("linkpreview: parse url: %w", err)
	}
	if err := validateURL(u); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; AgenticSMMBot/1.0; +link-preview)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("linkpreview: fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("linkpreview: unexpected status %d", resp.StatusCode)
	}
	if ct := strings.ToLower(resp.Header.Get("Content-Type")); ct != "" && !strings.Contains(ct, "html") {
		return nil, fmt.Errorf("linkpreview: unsupported content type %q", ct)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("linkpreview: read body: %w", err)
	}
	preview := parseHTML(string(body))
	preview.URL = resp.Request.URL.String()
	if preview.Title == "" && preview.Description == "" {
		return nil, errors.New("linkpreview: no metadata found")
	}
	return preview, nil
}

var (
	metaTagRe = regexp.MustCompile(`(?is)<meta\s+[^>]*>`)
	attrRe    = regexp.MustCompile(`(?is)([a-z:_-]+)\s*=\s*("([^"]*)"|'([^']*)')`)
	titleRe   = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	spaceRe   = regexp.MustCompile(`\s+`)
)

func parseHTML(doc string) *ports.LinkPreview {
	meta := map[string]string{}
	for _, tag := range metaTagRe.FindAllString(doc, -1) {
		attrs := map[string]string{}
		for _, m := range attrRe.FindAllStringSubmatch(tag, -1) {
			v := m[3]
			if v == "" {
				v = m[4]
			}
			attrs[strings.ToLower(m[1])] = v
		}
		key := strings.ToLower(attrs["property"])
		if key == "" {
			key = strings.ToLower(attrs["name"])
		}
		if key != "" && attrs["content"] != "" {
			if _, exists := meta[key]; !exists {
				meta[key] = attrs["content"]
			}
		}
	}
	title := firstNonEmpty(meta["og:title"], meta["twitter:title"])
	if title == "" {
		if m := titleRe.FindStringSubmatch(doc); m != nil {
			title = m[1]
		}
	}
	return &ports.LinkPreview{
		Title:       clean(title),
		Description: clean(firstNonEmpty(meta["og:description"], meta["twitter:description"], meta["description"])),
		SiteName:    clean(meta["og:site_name"]),
	}
}

func clean(s string) string {
	s = strings.TrimSpace(spaceRe.ReplaceAllString(html.UnescapeString(s), " "))
	if r := []rune(s); len(r) > maxFieldRunes {
		s = string(r[:maxFieldRunes]) + "…"
	}
	return s
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
