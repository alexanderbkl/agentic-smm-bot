package publisher

import (
	"errors"
	"fmt"
)

// TikTok's API reports business errors in the body with an HTTP 200 or 4xx, so
// the raw message alone ("Please review our integration guidelines") tells the
// user nothing. These codes are the ones a publisher actually hits, and each
// needs different advice.

// TikTok error codes worth acting on.
const (
	// TikTokErrUnauditedClient means the app has not passed TikTok's Content
	// Posting API audit: only private posts are allowed, and in practice even
	// SELF_ONLY is refused until the audit is granted.
	TikTokErrUnauditedClient = "unaudited_client_can_only_post_to_private_accounts"
	// TikTokErrScopeNotAuthorized means the token lacks the scope for the
	// endpoint (video.publish for direct post, video.upload for the inbox flow).
	TikTokErrScopeNotAuthorized = "scope_not_authorized"
	// TikTokErrURLOwnership means a PULL_FROM_URL domain is not verified in the
	// developer portal.
	TikTokErrURLOwnership = "url_ownership_unverified"
	// TikTokErrSpamRisk means TikTok throttled the account.
	TikTokErrSpamRisk = "spam_risk_too_many_posts"
)

// TikTokAPIError is a structured error returned by TikTok's Content Posting
// API, so callers can react to the code instead of matching English text.
type TikTokAPIError struct {
	Code     string
	Message  string
	Endpoint string
}

func (e *TikTokAPIError) Error() string {
	return fmt.Sprintf("tiktok %s returned error %s: %s", e.Endpoint, e.Code, e.Message)
}

// TikTokCode exposes the API error code without forcing the application layer
// to import this package: it type-asserts a one-method interface instead.
func (e *TikTokAPIError) TikTokCode() string { return e.Code }

// IsTikTokCode reports whether err is a TikTokAPIError with the given code.
func IsTikTokCode(err error, code string) bool {
	var apiErr *TikTokAPIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Code == code
}
