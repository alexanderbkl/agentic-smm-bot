package domain

import (
	"errors"
	"strings"
	"time"
)

// ErrPostDraftNotFound is returned when a post draft lookup finds no
// matching record.
var ErrPostDraftNotFound = errors.New("post draft not found")

const (
	// PostDraftStatusDraft is the default status assigned to a newly saved
	// post draft, before it has been published anywhere.
	PostDraftStatusDraft = "draft"
	// PostDraftStatusPublished marks a post draft that has been
	// successfully published to a social platform (e.g. Instagram).
	PostDraftStatusPublished = "published"
	// PostDraftStatusScheduled marks a post draft that has been queued for
	// later publishing via the background job queue (see internal/adapters/jobs).
	PostDraftStatusScheduled = "scheduled"
)

type PostDraft struct {
	ID        int64
	ClientID  int64
	UserID    int64
	Variation int
	Caption   string
	// CaptionInstagram, CaptionTikTok and CaptionLinkedIn are the
	// platform-specific copy variants (Omni-Channel Splitter). Any may be
	// empty for drafts saved before they existed, in which case Caption is
	// used.
	CaptionInstagram string
	CaptionTikTok    string
	CaptionLinkedIn  string
	Hashtags         string
	ImagePrompt      string
	Status           string
	CreatedAt        time.Time
	UpdatedAt        time.Time
	// ScheduledAt is the time at which a scheduled draft should be
	// published, set only when Status is PostDraftStatusScheduled.
	ScheduledAt *time.Time
	// ScheduledChatID is the Telegram chat ID to notify once the
	// background job has attempted to publish this draft, since the
	// worker has no in-flight Telegram update to reply to.
	ScheduledChatID *int64
	// RiverJobID is the ID of the River job enqueued to publish this
	// draft, if any.
	RiverJobID *int64
	// LLMProvider is the name of the text-generation provider (e.g.
	// "openai", "gemini") that produced this draft, if known.
	LLMProvider *string
	// CostUSD is the estimated cost of the text generation that produced
	// this draft, if known.
	CostUSD *float64
}

// CaptionFor returns the caption to publish on platform ("instagram",
// "tiktok" or "linkedin"), falling back to the generic Caption when the
// platform-specific variant is empty. Hashtags are appended for Instagram
// and for the generic fallback; the TikTok and LinkedIn variants already
// carry their own (minimal) hashtags.
func (d PostDraft) CaptionFor(platform string) string {
	var caption string
	switch platform {
	case "tiktok":
		caption = strings.TrimSpace(d.CaptionTikTok)
		if caption != "" {
			return caption
		}
	case "linkedin":
		caption = strings.TrimSpace(d.CaptionLinkedIn)
		if caption != "" {
			return caption
		}
	case "instagram":
		caption = strings.TrimSpace(d.CaptionInstagram)
	}
	if caption == "" {
		caption = strings.TrimSpace(d.Caption)
	}
	if hashtags := strings.TrimSpace(d.Hashtags); hashtags != "" && !strings.Contains(caption, hashtags) {
		caption = caption + "\n\n" + hashtags
	}
	return caption
}
