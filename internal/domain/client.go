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
	ID       int64
	UserID   int64
	Name     string
	Material string
	Goals    string
	Platform string
	Language string
	Status   string
	// InstagramAccountID is the Instagram Business/Creator account ID used
	// as the Graph API publishing target. Nil means Instagram publishing
	// hasn't been configured for this client yet.
	InstagramAccountID *string
	// InstagramAccessToken is the long-lived Meta Graph API access token
	// authorized to publish on behalf of InstagramAccountID.
	InstagramAccessToken *string
	// InstagramTokenExpiresAt records when InstagramAccessToken expires,
	// if known, so callers can warn/refresh ahead of expiry.
	InstagramTokenExpiresAt *time.Time
	// TikTokOpenID is the TikTok user's open_id, the account identifier
	// used as the Content Posting API's publishing target. Nil means
	// TikTok publishing hasn't been configured for this client yet.
	TikTokOpenID *string
	// TikTokAccessToken is the TikTok access token authorized to publish
	// on behalf of TikTokOpenID via the Content Posting API.
	TikTokAccessToken *string
	// TikTokTokenExpiresAt records when TikTokAccessToken expires, if
	// known, so callers can warn/refresh ahead of expiry.
	TikTokTokenExpiresAt *time.Time
	// TikTokRefreshToken is the OAuth refresh token (valid ~365 days) used
	// to mint a new TikTokAccessToken once it expires. Nil for credentials
	// entered manually.
	TikTokRefreshToken *string
	// TikTokRefreshTokenExpiresAt records when TikTokRefreshToken expires.
	TikTokRefreshTokenExpiresAt *time.Time
	// LinkedInPersonURN is the member's URN ("urn:li:person:{sub}"), the
	// author used when publishing through LinkedIn's Posts API. Nil means
	// LinkedIn publishing hasn't been configured for this client yet.
	LinkedInPersonURN *string
	// LinkedInAccessToken is the OAuth access token (valid ~60 days)
	// authorized with the w_member_social scope.
	LinkedInAccessToken *string
	// LinkedInTokenExpiresAt records when LinkedInAccessToken expires.
	// LinkedIn issues no refresh token to standard apps, so the member
	// must reconnect after this time.
	LinkedInTokenExpiresAt *time.Time
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// HasLinkedInCredentials reports whether the client has both a LinkedIn
// person URN and access token configured, i.e. is ready to publish via
// ports.SocialPublisher.
func (c Client) HasLinkedInCredentials() bool {
	return c.LinkedInPersonURN != nil && *c.LinkedInPersonURN != "" &&
		c.LinkedInAccessToken != nil && *c.LinkedInAccessToken != ""
}

// LinkedInTokens is the result of a LinkedIn OAuth token exchange.
type LinkedInTokens struct {
	PersonURN            string
	AccessToken          string
	AccessTokenExpiresAt time.Time
}

// HasInstagramCredentials reports whether the client has both an Instagram
// account ID and access token configured, i.e. is ready to publish via
// ports.SocialPublisher.
func (c Client) HasInstagramCredentials() bool {
	return c.InstagramAccountID != nil && *c.InstagramAccountID != "" &&
		c.InstagramAccessToken != nil && *c.InstagramAccessToken != ""
}

// HasTikTokCredentials reports whether the client has both a TikTok
// open_id and access token configured, i.e. is ready to publish via
// ports.SocialPublisher.
func (c Client) HasTikTokCredentials() bool {
	return c.TikTokOpenID != nil && *c.TikTokOpenID != "" &&
		c.TikTokAccessToken != nil && *c.TikTokAccessToken != ""
}

// TikTokTokens is the result of a TikTok OAuth token exchange or refresh.
type TikTokTokens struct {
	OpenID                string
	AccessToken           string
	AccessTokenExpiresAt  time.Time
	RefreshToken          string
	RefreshTokenExpiresAt time.Time
}
