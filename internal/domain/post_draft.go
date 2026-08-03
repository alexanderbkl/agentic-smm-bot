package domain

import (
	"errors"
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
)

type PostDraft struct {
	ID          int64
	ClientID    int64
	UserID      int64
	Variation   int
	Caption     string
	Hashtags    string
	ImagePrompt string
	Status      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
