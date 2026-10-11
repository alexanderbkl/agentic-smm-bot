package domain

import "time"

// Kinds of billable generation recorded in the usage ledger.
const (
	UsageKindText  = "text"
	UsageKindImage = "image"
	UsageKindVideo = "video"
)

// UsageEvent is one billable generation attributed to a user.
type UsageEvent struct {
	ID        int64
	UserID    int64
	Kind      string
	Provider  string
	CostUSD   float64
	CreatedAt time.Time
}

// UsageKindTotal is the summed cost of one usage kind.
type UsageKindTotal struct {
	Kind    string
	Count   int64
	CostUSD float64
}

// UsageSummary is a user's total spend, overall and per kind.
type UsageSummary struct {
	UserID   int64
	TotalUSD float64
	ByKind   []UsageKindTotal
}

// UsageBounds are the inclusive UTC start instants of the reporting periods.
type UsageBounds struct {
	Day   time.Time
	Week  time.Time
	Month time.Time
}

// UsageReport is a user's spend for the current day, week, month and
// all time.
type UsageReport struct {
	UserID int64
	Day    UsageSummary
	Week   UsageSummary
	Month  UsageSummary
	Total  UsageSummary
}
