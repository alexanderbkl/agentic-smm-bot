package domain

import (
	"errors"
	"time"
)

const (
	ClientStatusActive = "active"
)

// ErrClientNotFound is returned when a client lookup finds no matching record.
var ErrClientNotFound = errors.New("client not found")

// Client represents a Telegram user's managed social media client/brand.
type Client struct {
	ID        int64
	UserID    int64
	Name      string
	Material  string
	Goals     string
	Platform  string
	Language  string
	Status    string
	CreatedAt time.Time
	UpdatedAt time.Time
}
