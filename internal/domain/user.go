package domain

import (
	"errors"
	"time"
)

const (
	UserStatusActive            = "active"
	UserStatusPendingOnboarding = "pending_onboarding"
)

// ErrUserNotFound is returned when a user lookup finds no matching record.
var ErrUserNotFound = errors.New("user not found")

// User represents a Telegram end user known to the bot.
type User struct {
	ID           int64
	TelegramID   int64
	Username     string
	FirstName    string
	LanguageCode string
	Status       string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	LastSeenAt   time.Time
}
