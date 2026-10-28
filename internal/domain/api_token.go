package domain

import (
	"errors"
	"time"
)

// APITokenPrefix marks every raw personal API token so the HTTP auth
// middleware can tell it apart from a web session JWT, and so leaked
// tokens are easy to recognise by secret scanners.
const APITokenPrefix = "smm_live_"

// ErrAPITokenNotFound is returned when no API token matches a lookup (or
// the token belongs to a different user).
var ErrAPITokenNotFound = errors.New("api token not found")

// ErrAPITokenExpired is returned when a raw API token is presented after
// its ExpiresAt has passed.
var ErrAPITokenExpired = errors.New("api token expired")

// APIToken is a long-lived personal access token that lets external
// providers call the REST API on a user's behalf. Only the SHA-256 hash of
// the raw token is persisted; the raw value is shown once at creation.
type APIToken struct {
	ID     int64
	UserID int64
	Name   string
	// TokenHash is the hex-encoded SHA-256 of the raw token.
	TokenHash string
	// Prefix is the non-secret leading part of the raw token (APITokenPrefix
	// plus a few random characters) shown in the UI to identify it.
	Prefix     string
	ExpiresAt  *time.Time
	LastUsedAt *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// IsExpired reports whether the token can no longer be used at now.
func (t APIToken) IsExpired(now time.Time) bool {
	return t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)
}
