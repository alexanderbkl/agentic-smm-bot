// Package i18n is the bot's small translation library. It holds every
// user-facing string keyed by a short dotted key (e.g. "menu.new_client")
// and exposes a single T lookup function used throughout the application
// and adapter layers to render text in the caller's preferred language.
package i18n

import (
	"fmt"
	"strings"
)

// Language is an ISO 639-1 language code supported by the bot.
type Language string

const (
	English Language = "en"
	Spanish Language = "es"
	Russian Language = "ru"
	German  Language = "de"
)

// Default is the language used when a user has no preference stored yet, or
// when their preference/Telegram locale isn't one we support.
const Default Language = English

// Supported lists every language the bot can render, in the order they
// should be offered to users (e.g. in the /language picker).
var Supported = []Language{English, Spanish, Russian, German}

// displayNames holds the native, language-neutral label shown for each
// language in the picker UI.
var displayNames = map[Language]string{
	English: "English 🇬🇧",
	Spanish: "Español 🇪🇸",
	Russian: "Русский 🇷🇺",
	German:  "Deutsch 🇩🇪",
}

// IsSupported reports whether code (case-insensitive) is one of Supported.
func IsSupported(code string) bool {
	_, ok := indexOf(Language(strings.ToLower(strings.TrimSpace(code))))
	return ok
}

// Normalize maps a raw language code (as reported by Telegram, e.g. "en-US",
// "ES", or an unsupported code) to one of Supported, falling back to
// Default when there is no reasonable match.
func Normalize(code string) Language {
	code = strings.ToLower(strings.TrimSpace(code))
	if code == "" {
		return Default
	}
	// Telegram (and browsers) commonly send locales like "en-US" or "pt_BR";
	// only the primary subtag is relevant for our purposes.
	if idx := strings.IndexAny(code, "-_"); idx != -1 {
		code = code[:idx]
	}
	if lang, ok := indexOf(Language(code)); ok {
		return lang
	}
	return Default
}

func indexOf(lang Language) (Language, bool) {
	for _, l := range Supported {
		if l == lang {
			return l, true
		}
	}
	return "", false
}

// DisplayName returns the native, human-readable name for lang, falling
// back to the raw code if it isn't recognized.
func DisplayName(lang Language) string {
	if name, ok := displayNames[lang]; ok {
		return name
	}
	return string(lang)
}

// T looks up key in lang's translation table and formats it with args (via
// fmt.Sprintf) when any are given. It falls back to Default's translation,
// and finally to the key itself, if a translation is missing.
func T(lang Language, key string, args ...interface{}) string {
	msg, ok := translations[lang][key]
	if !ok {
		msg, ok = translations[Default][key]
		if !ok {
			msg = key
		}
	}

	if len(args) == 0 {
		return msg
	}
	return fmt.Sprintf(msg, args...)
}
