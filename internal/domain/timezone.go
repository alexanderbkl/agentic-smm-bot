package domain

import "time"

// TimezoneOption is a selectable timezone: an IANA name plus a label.
type TimezoneOption struct {
	Name  string
	Label string
}

// Timezones is the curated list offered in the Telegram timezone picker.
// DST-aware IANA zones are used so offsets stay correct all year.
var Timezones = []TimezoneOption{
	{"Europe/Madrid", "🇪🇸 Madrid"},
	{"Atlantic/Canary", "🇮🇨 Canary Islands"},
	{"Europe/London", "🇬🇧 London"},
	{"Europe/Lisbon", "🇵🇹 Lisbon"},
	{"Europe/Paris", "🇫🇷 Paris"},
	{"Europe/Berlin", "🇩🇪 Berlin"},
	{"Europe/Rome", "🇮🇹 Rome"},
	{"Europe/Athens", "🇬🇷 Athens"},
	{"Europe/Moscow", "🇷🇺 Moscow"},
	{"Europe/Istanbul", "🇹🇷 Istanbul"},
	{"Asia/Dubai", "🇦🇪 Dubai"},
	{"Asia/Kolkata", "🇮🇳 India"},
	{"Asia/Bangkok", "🇹🇭 Bangkok"},
	{"Asia/Shanghai", "🇨🇳 Shanghai"},
	{"Asia/Tokyo", "🇯🇵 Tokyo"},
	{"Australia/Sydney", "🇦🇺 Sydney"},
	{"Pacific/Auckland", "🇳🇿 Auckland"},
	{"America/Sao_Paulo", "🇧🇷 São Paulo"},
	{"America/Argentina/Buenos_Aires", "🇦🇷 Buenos Aires"},
	{"America/Bogota", "🇨🇴 Bogotá"},
	{"America/Mexico_City", "🇲🇽 Mexico City"},
	{"America/New_York", "🇺🇸 New York"},
	{"America/Chicago", "🇺🇸 Chicago"},
	{"America/Denver", "🇺🇸 Denver"},
	{"America/Los_Angeles", "🇺🇸 Los Angeles"},
	{"UTC", "🌐 UTC"},
}

// TimezoneByIndex returns the option at index, if valid.
func TimezoneByIndex(index int) (TimezoneOption, bool) {
	if index < 0 || index >= len(Timezones) {
		return TimezoneOption{}, false
	}
	return Timezones[index], true
}

// LoadTimezone resolves an IANA name, falling back to UTC for an empty or
// unknown name.
func LoadTimezone(name string) *time.Location {
	if name == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}
