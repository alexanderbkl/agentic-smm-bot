package application

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// maxTrendInputRunes bounds the pasted trend so a huge paste can't blow
// up the prompt (and the bill).
const maxTrendInputRunes = 4000

// maxDraftTextRunes bounds the draft copy sent to CritiqueDraft.
const maxDraftTextRunes = 6000

// maxDraftImageBytes bounds images sent to CritiqueDraft.
const maxDraftImageBytes = 10 << 20

var trendURLRe = regexp.MustCompile(`https?://[^\s<>"'\x60]+`)

// enrichTrendInput truncates the pasted trend and, when it contains a URL
// and a previewer is configured, appends the page's title/description so
// the LLM knows what the link is about. Fetch failures are ignored: the
// raw input is still useful on its own.
func enrichTrendInput(ctx context.Context, previewer ports.LinkPreviewer, input string) string {
	input = truncateRunes(strings.TrimSpace(input), maxTrendInputRunes)
	if previewer == nil {
		return input
	}
	link := trendURLRe.FindString(input)
	if link == "" {
		return input
	}
	link = strings.TrimRight(link, ".,;:!?)]}")
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	preview, err := previewer.Preview(ctx, link)
	if err != nil || preview == nil {
		if err != nil {
			log.Printf("newsjack: link preview %q: %v", link, err)
		}
		return input
	}
	var b strings.Builder
	b.WriteString(input)
	b.WriteString("\n\nLinked page metadata:")
	if preview.SiteName != "" {
		fmt.Fprintf(&b, "\nSite: %s", preview.SiteName)
	}
	if preview.Title != "" {
		fmt.Fprintf(&b, "\nTitle: %s", preview.Title)
	}
	if preview.Description != "" {
		fmt.Fprintf(&b, "\nDescription: %s", preview.Description)
	}
	return b.String()
}
