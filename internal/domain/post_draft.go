package domain

import (
	"errors"
	"time"
)

// ErrPostDraftNotFound is returned when a post draft lookup finds no
// matching record.
var ErrPostDraftNotFound = errors.New("post draft not found")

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
