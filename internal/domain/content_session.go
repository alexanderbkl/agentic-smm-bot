package domain

import (
	"errors"
	"time"
)

const (
	// ContentSessionKindPostIdeas and ContentSessionKindNewsjack record
	// which Content Engine flow produced a session.
	ContentSessionKindPostIdeas = "post_ideas"
	ContentSessionKindNewsjack  = "newsjack"

	// ContentSessionStatusActive marks a session whose variations have not
	// been turned into a post draft yet; ContentSessionStatusCompleted
	// marks one a variation was saved from.
	ContentSessionStatusActive    = "active"
	ContentSessionStatusCompleted = "completed"
)

// ErrContentSessionNotFound is returned when a content session lookup finds
// no matching record.
var ErrContentSessionNotFound = errors.New("content session not found")

// ContentSessionVariation is one persisted LLM post variation.
type ContentSessionVariation struct {
	Caption          string   `json:"caption"`
	CaptionInstagram string   `json:"caption_instagram"`
	CaptionTikTok    string   `json:"caption_tiktok"`
	Hashtags         []string `json:"hashtags"`
	ImagePrompt      string   `json:"image_prompt"`
	CostUSD          *float64 `json:"cost_usd,omitempty"`
}

// ContentSession is an in-progress Content Engine generation: the raw
// inputs plus the variations returned by the LLM, persisted before any
// variation becomes a PostDraft.
type ContentSession struct {
	ID       int64
	ClientID int64
	UserID   int64
	Kind     string
	// Topic is the user topic (post ideas) or trend input (newsjack).
	Topic string
	// Instructions holds the latest modify instructions applied.
	Instructions string
	Language     string
	SystemPrompt string
	Variations   []ContentSessionVariation
	Status       string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}
