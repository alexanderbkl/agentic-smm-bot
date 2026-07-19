package domain

import "time"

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
