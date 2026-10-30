// Package textlimit holds per-platform text length limits and a helper to
// truncate text to fit them.
package textlimit

const (
	InstagramCaption     = 2200
	TelegramMediaCaption = 1024
	TelegramMessage      = 4096
	// TikTokTitle is the max video post title length (UTF-16 code units)
	// accepted by TikTok's Content Posting API.
	TikTokTitle = 2200
	// LinkedInPost is the max post commentary length (characters) accepted
	// by LinkedIn's Posts API.
	LinkedInPost = 3000
)

const ellipsis = "…"

// Truncate shortens s to at most max characters (runes), ending with an
// ellipsis when truncated.
func Truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + ellipsis
}

// TruncateUTF16 shortens s to at most max UTF-16 code units, ending with an
// ellipsis when truncated.
func TruncateUTF16(s string, max int) string {
	n := 0
	for _, r := range s {
		n += utf16Len(r)
	}
	if n <= max {
		return s
	}
	budget := max - 1
	n = 0
	for i, r := range s {
		l := utf16Len(r)
		if n+l > budget {
			return s[:i] + ellipsis
		}
		n += l
	}
	return s
}

func utf16Len(r rune) int {
	if r >= 0x10000 {
		return 2
	}
	return 1
}
