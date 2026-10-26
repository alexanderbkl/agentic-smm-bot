package ports

import "context"

// LinkPreview is the metadata extracted from a web page.
type LinkPreview struct {
	URL         string
	Title       string
	Description string
	SiteName    string
}

// LinkPreviewer fetches a public web page and extracts its title and
// description (Open Graph/Twitter card/meta tags), used to enrich the
// trend pasted into the Newsjack flow. Implementations must refuse
// non-public destinations (SSRF protection).
type LinkPreviewer interface {
	Preview(ctx context.Context, rawURL string) (*LinkPreview, error)
}
