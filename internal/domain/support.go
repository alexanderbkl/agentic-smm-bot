package domain

import (
	"errors"
	"time"
)

const (
	SupportStatusOpen      = "open"
	SupportStatusAnswered  = "answered"
	SupportStatusResolved  = "resolved"
	SupportStatusDiscarded = "discarded"
)

// ErrSupportRequestNotFound is returned when a support request ID is unknown.
var ErrSupportRequestNotFound = errors.New("support request not found")

// SupportRequest is a petition a user sent through the Support button.
type SupportRequest struct {
	ID         int64
	UserID     int64
	TelegramID int64
	Username   string
	FirstName  string
	Message    string
	Status     string
	AdminReply string
	CreatedAt  time.Time
}

// ValidSupportStatus reports whether s is a known status.
func ValidSupportStatus(s string) bool {
	switch s {
	case SupportStatusOpen, SupportStatusAnswered, SupportStatusResolved, SupportStatusDiscarded:
		return true
	}
	return false
}
