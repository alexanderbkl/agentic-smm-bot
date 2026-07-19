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
	// PreferredLanguage is the language the user has selected (or was
	// defaulted to) for bot replies, e.g. "en", "es", "ru", "de". Unlike
	// LanguageCode (Telegram's client-reported locale), this is explicitly
	// chosen by the user via /language and persisted across sessions.
	PreferredLanguage string
	Status            string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	LastSeenAt        time.Time
}
