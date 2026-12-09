package httpapi

import (
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// --- Auth ------------------------------------------------------------

type authExchangeRequest struct {
	Token string `json:"token"`
}

type authExchangeResponse struct {
	AccessToken string    `json:"access_token"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// --- Clients -----------------------------------------------------------

type clientDTO struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Material  string    `json:"material"`
	Goals     string    `json:"goals"`
	Platform  string    `json:"platform"`
	Language  string    `json:"language"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`

	InstagramConnected        bool       `json:"instagram_connected"`
	TikTokConnected           bool       `json:"tiktok_connected"`
	TikTokTokenExpiresAt      *time.Time `json:"tiktok_token_expires_at,omitempty"`
	TikTokRefreshTokenExpires *time.Time `json:"tiktok_refresh_token_expires_at,omitempty"`
	LinkedInConnected         bool       `json:"linkedin_connected"`
	LinkedInTokenExpiresAt    *time.Time `json:"linkedin_token_expires_at,omitempty"`
}

func toClientDTO(c domain.Client) clientDTO {
	return clientDTO{
		ID:        c.ID,
		Name:      c.Name,
		Material:  c.Material,
		Goals:     c.Goals,
		Platform:  c.Platform,
		Language:  c.Language,
		Status:    c.Status,
		CreatedAt: c.CreatedAt,

		InstagramConnected:        c.HasInstagramCredentials(),
		TikTokConnected:           c.HasTikTokCredentials(),
		TikTokTokenExpiresAt:      c.TikTokTokenExpiresAt,
		TikTokRefreshTokenExpires: c.TikTokRefreshTokenExpiresAt,
		LinkedInConnected:         c.HasLinkedInCredentials(),
		LinkedInTokenExpiresAt:    c.LinkedInTokenExpiresAt,
	}
}

func toClientDTOs(clients []domain.Client) []clientDTO {
	out := make([]clientDTO, 0, len(clients))
	for _, c := range clients {
		out = append(out, toClientDTO(c))
	}
	return out
}

type clientListResponse struct {
	Clients []clientDTO `json:"clients"`
}

type clientRequest struct {
	Name     string `json:"name"`
	Material string `json:"material"`
	Goals    string `json:"goals"`
	Platform string `json:"platform"`
	Language string `json:"language"`
}

func (r clientRequest) toInput() application.ClientInput {
	return application.ClientInput{
		Name:     r.Name,
		Material: r.Material,
		Goals:    r.Goals,
		Platform: r.Platform,
		Language: r.Language,
	}
}

// --- LLM content engine -------------------------------------------------

type postIdeasRequest struct {
	ClientID int64  `json:"client_id"`
	Topic    string `json:"topic"`
	Language string `json:"language"`
	// Model selects the text LLM ("openai" or "gemini"); empty = default.
	Model string `json:"model,omitempty"`
	// Provider is an alias of Model.
	Provider string `json:"provider,omitempty"`
}

type modifyPostIdeaRequest struct {
	ClientID int64 `json:"client_id"`
	// SessionID and VariationIndex optionally identify the persisted
	// content session variation to replace with the modified one.
	SessionID      int64  `json:"session_id,omitempty"`
	VariationIndex int    `json:"variation_index,omitempty"`
	SystemPrompt   string `json:"system_prompt,omitempty"` // accepted for compatibility; ignored, the server rebuilds it
	OriginalText   string `json:"original_text"`
	Instructions   string `json:"instructions"`
	Language       string `json:"language"`
	Model          string `json:"model,omitempty"`
	Provider       string `json:"provider,omitempty"`
}

type modifyPostIdeaResponse struct {
	Variation postVariationDTO `json:"variation"`
}

type postVariationDTO struct {
	Caption          string   `json:"caption"`
	CaptionInstagram string   `json:"caption_instagram,omitempty"`
	CaptionTikTok    string   `json:"caption_tiktok,omitempty"`
	CaptionLinkedIn  string   `json:"caption_linkedin,omitempty"`
	Hashtags         []string `json:"hashtags"`
	ImagePrompt      string   `json:"image_prompt,omitempty"`
	CostUSD          *float64 `json:"cost_usd,omitempty"`
}

func toPostVariationDTO(v ports.PostVariation) postVariationDTO {
	return postVariationDTO{
		Caption:          v.Caption,
		CaptionInstagram: v.CaptionInstagram,
		CaptionTikTok:    v.CaptionTikTok,
		CaptionLinkedIn:  v.CaptionLinkedIn,
		Hashtags:         v.Hashtags,
		ImagePrompt:      v.ImagePrompt,
		CostUSD:          v.CostUSD,
	}
}

type postIdeasResponse struct {
	// SessionID is the persisted content session, omitted when
	// persistence is unavailable.
	SessionID  int64               `json:"session_id,omitempty"`
	Variations [3]postVariationDTO `json:"variations"`
}

type contentSessionDTO struct {
	ID           int64              `json:"id"`
	ClientID     int64              `json:"client_id"`
	Kind         string             `json:"kind"`
	Topic        string             `json:"topic"`
	Instructions string             `json:"instructions"`
	Language     string             `json:"language"`
	Status       string             `json:"status"`
	Variations   []postVariationDTO `json:"variations"`
	// Metadata carries per-kind payloads that do not fit the variations
	// array (roast critique + draft input, post_modify alternates, …).
	Metadata  map[string]any `json:"metadata"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

type contentSessionListResponse struct {
	Sessions []contentSessionDTO `json:"sessions"`
	Total    int64               `json:"total"`
	Limit    int                 `json:"limit"`
	Offset   int                 `json:"offset"`
}

func toContentSessionDTO(s domain.ContentSession) contentSessionDTO {
	variations := make([]postVariationDTO, 0, len(s.Variations))
	for _, v := range s.Variations {
		hashtags := v.Hashtags
		if hashtags == nil {
			hashtags = []string{}
		}
		variations = append(variations, postVariationDTO{
			Caption:          v.Caption,
			CaptionInstagram: v.CaptionInstagram,
			CaptionTikTok:    v.CaptionTikTok,
			CaptionLinkedIn:  v.CaptionLinkedIn,
			Hashtags:         hashtags,
			ImagePrompt:      v.ImagePrompt,
			CostUSD:          v.CostUSD,
		})
	}
	metadata := s.Metadata
	if metadata == nil {
		metadata = map[string]any{}
	}
	return contentSessionDTO{
		ID: s.ID, ClientID: s.ClientID, Kind: s.Kind, Topic: s.Topic,
		Instructions: s.Instructions, Language: s.Language, Status: s.Status,
		Variations: variations, Metadata: metadata, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
}

// --- Post drafts ---------------------------------------------------------

type postDraftDTO struct {
	ID        int64  `json:"id"`
	ClientID  int64  `json:"client_id"`
	Variation int    `json:"variation_index"`
	Caption   string `json:"caption"`
	// CaptionInstagram/CaptionTikTok/CaptionLinkedIn are the
	// platform-specific variants (empty for drafts saved before the
	// Omni-Channel Splitter).
	CaptionInstagram string     `json:"caption_instagram"`
	CaptionTikTok    string     `json:"caption_tiktok"`
	CaptionLinkedIn  string     `json:"caption_linkedin"`
	Hashtags         []string   `json:"hashtags"`
	ImagePrompt      string     `json:"image_prompt,omitempty"`
	CostUSD          *float64   `json:"cost_usd,omitempty"`
	Status           string     `json:"status"`
	CreatedAt        time.Time  `json:"created_at"`
	ScheduledAt      *time.Time `json:"scheduled_at,omitempty"`
	// Images and Videos are the media attached to the post (list endpoint).
	Images []mediaDTO `json:"images"`
	Videos []mediaDTO `json:"videos"`
}

func toPostDraftDTO(d domain.PostDraft) postDraftDTO {
	var hashtags []string
	if d.Hashtags != "" {
		hashtags = splitHashtags(d.Hashtags)
	}
	return postDraftDTO{
		ID:               d.ID,
		ClientID:         d.ClientID,
		Variation:        d.Variation,
		Caption:          d.Caption,
		CaptionInstagram: d.CaptionInstagram,
		CaptionTikTok:    d.CaptionTikTok,
		CaptionLinkedIn:  d.CaptionLinkedIn,
		Hashtags:         hashtags,
		ImagePrompt:      d.ImagePrompt,
		CostUSD:          d.CostUSD,
		Status:           d.Status,
		CreatedAt:        d.CreatedAt,
		ScheduledAt:      d.ScheduledAt,
		Images:           []mediaDTO{},
		Videos:           []mediaDTO{},
	}
}

type postListResponse struct {
	Posts []postDraftDTO `json:"posts"`
}

type createPostRequest struct {
	ClientID int64 `json:"client_id"`
	// SessionID optionally marks the originating content session completed.
	SessionID        int64    `json:"session_id,omitempty"`
	VariationIndex   int      `json:"variation_index"`
	Caption          string   `json:"caption"`
	CaptionInstagram string   `json:"caption_instagram,omitempty"`
	CaptionTikTok    string   `json:"caption_tiktok,omitempty"`
	CaptionLinkedIn  string   `json:"caption_linkedin,omitempty"`
	Hashtags         []string `json:"hashtags"`
	ImagePrompt      string   `json:"image_prompt,omitempty"`
	CostUSD          *float64 `json:"cost_usd,omitempty"`
}

type publishRequest struct {
	Platform string `json:"platform"`
}

type publishResponse struct {
	MediaID string `json:"media_id"`
	// Private reports that the post was created but is visible only to the
	// account owner (TikTok keeps unaudited apps on SELF_ONLY visibility).
	Private bool `json:"private,omitempty"`
}

type scheduleRequest struct {
	ScheduledAt time.Time `json:"scheduled_at"`
}

// --- Images/Videos -------------------------------------------------------

type generateImageRequest struct {
	ClientID       int64  `json:"client_id"`
	Prompt         string `json:"prompt"`
	VariationIndex int    `json:"variation_index"`
	Language       string `json:"language"`
	// Standalone starts a detached generation (no post variation) that is
	// immediately saved, mirroring the bot's standalone image wizard.
	Standalone bool   `json:"standalone,omitempty"`
	Model      string `json:"model,omitempty"`
	Provider   string `json:"provider,omitempty"`
}

type mediaDTO struct {
	ID          int64  `json:"id"`
	ClientID    int64  `json:"client_id"`
	PostDraftID *int64 `json:"post_draft_id,omitempty"`
	ImageID     *int64 `json:"image_id,omitempty"`
	Provider    string `json:"provider,omitempty"`
	Prompt      string `json:"prompt,omitempty"`
	// VariationIndex is the wizard variation (0-2), or -1 for detached
	// standalone media.
	VariationIndex int       `json:"variation_index"`
	Status         string    `json:"status"`
	URL            *string   `json:"url"`
	CostUSD        *float64  `json:"cost_usd,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type imageListResponse struct {
	Images []mediaDTO `json:"images"`
}

type videoListResponse struct {
	Videos []mediaDTO `json:"videos"`
}

type generateVideoRequest struct {
	// ImageID starts image-to-video from an existing generated image.
	ImageID int64 `json:"image_id"`
	// ClientID is required when ImageID is 0 (uploaded source media).
	ClientID int64  `json:"client_id,omitempty"`
	Prompt   string `json:"prompt,omitempty"`
	// NegativePrompt describes motion to avoid.
	NegativePrompt string `json:"negative_prompt,omitempty"`
	Language       string `json:"language"`
	Model          string `json:"model,omitempty"`
	Provider       string `json:"provider,omitempty"`
	// DurationSeconds is the video length (5-30, steps of 5); 0 = 5s.
	DurationSeconds int `json:"duration_seconds,omitempty"`
	// Standalone marks a detached generation (no post variation).
	Standalone bool `json:"standalone,omitempty"`
	// SourceBase64 is an uploaded image or video used as the first frame
	// when ImageID is 0. SourceType is "image" (default) or "video".
	SourceBase64 string `json:"source_base64,omitempty"`
	SourceType   string `json:"source_type,omitempty"`
}

// keepRequest attaches media to a post draft. Omit post_draft_id (or send 0)
// to create a new draft for standalone media, mirroring the bot.
type keepRequest struct {
	PostDraftID int64 `json:"post_draft_id,omitempty"`
}

// updateDraftTextRequest is the body of PUT /posts/{id}.
type updateDraftTextRequest struct {
	Caption          string   `json:"caption"`
	CaptionInstagram string   `json:"caption_instagram,omitempty"`
	CaptionTikTok    string   `json:"caption_tiktok,omitempty"`
	CaptionLinkedIn  string   `json:"caption_linkedin,omitempty"`
	Hashtags         []string `json:"hashtags,omitempty"`
}

// rewriteDraftTextRequest is the body of POST /posts/{id}/text/rewrite.
type rewriteDraftTextRequest struct {
	Instructions string `json:"instructions"`
	Language     string `json:"language,omitempty"`
	Model        string `json:"model,omitempty"`
	Provider     string `json:"provider,omitempty"`
}

// regenerateMediaRequest is the body of POST /posts/{id}/media/regenerate.
type regenerateMediaRequest struct {
	Model    string `json:"model,omitempty"`
	Provider string `json:"provider,omitempty"`
}

// splitHashtags splits a space-separated hashtags string (as stored by
// application.WebUseCase.SaveDraft, mirroring BotUseCase's convention)
// back into a slice for JSON responses.
func splitHashtags(s string) []string {
	var out []string
	start := -1
	for i, r := range s {
		if r == ' ' || r == '\n' || r == '\t' {
			if start >= 0 {
				out = append(out, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, s[start:])
	}
	return out
}

// --- Pricing -------------------------------------------------------------

type modelPriceDTO struct {
	Provider         string  `json:"provider"`
	Label            string  `json:"label"`
	MarkupPercent    float64 `json:"markup_percent"`
	EstimatedCostUSD float64 `json:"estimated_cost_usd"`
}

type videoModelPriceDTO struct {
	modelPriceDTO
	PricePerSecondUSD   float64 `json:"price_per_second_usd"`
	PerInputImageUSD    float64 `json:"per_input_image_usd"`
	MinDurationSeconds  int     `json:"min_duration_seconds"`
	MaxDurationSeconds  int     `json:"max_duration_seconds"`
	DurationStepSeconds int     `json:"duration_step_seconds"`
}

type pricingMatrixResponse struct {
	Text  []modelPriceDTO      `json:"text"`
	Image []modelPriceDTO      `json:"image"`
	Video []videoModelPriceDTO `json:"video"`
}

func toModelPriceDTO(m application.ModelPrice) modelPriceDTO {
	return modelPriceDTO{Provider: m.Provider, Label: m.Label, MarkupPercent: m.MarkupPercent, EstimatedCostUSD: m.EstimatedCostUSD}
}

func toPricingMatrixResponse(m application.PricingMatrix) pricingMatrixResponse {
	out := pricingMatrixResponse{Text: []modelPriceDTO{}, Image: []modelPriceDTO{}, Video: []videoModelPriceDTO{}}
	for _, t := range m.Text {
		out.Text = append(out.Text, toModelPriceDTO(t))
	}
	for _, i := range m.Image {
		out.Image = append(out.Image, toModelPriceDTO(i))
	}
	for _, v := range m.Video {
		out.Video = append(out.Video, videoModelPriceDTO{
			modelPriceDTO: toModelPriceDTO(v.ModelPrice), PricePerSecondUSD: v.PricePerSecondUSD,
			PerInputImageUSD: v.PerInputImageUSD, MinDurationSeconds: v.MinDurationSeconds,
			MaxDurationSeconds: v.MaxDurationSeconds, DurationStepSeconds: v.DurationStepSeconds,
		})
	}
	return out
}

// --- Referrals -----------------------------------------------------------

type referralModelDTO struct {
	Provider        string  `json:"provider"`
	Kind            string  `json:"kind"`
	Label           string  `json:"label"`
	MarkupPercent   float64 `json:"markup_percent"`
	ReferrerPercent float64 `json:"referrer_percent"`
	EarnedUSD       float64 `json:"earned_usd"`
}

type referralResponse struct {
	Code               string             `json:"code"`
	Link               string             `json:"link"`
	ReferredCount      int64              `json:"referred_count"`
	TotalEarnedUSD     float64            `json:"total_earned_usd"`
	SharePercent       float64            `json:"share_percent"`
	SignupBonusUSD     float64            `json:"signup_bonus_usd"`
	ReferredBonusUSD   float64            `json:"referred_bonus_usd"`
	Models             []referralModelDTO `json:"models"`
	WithdrawalsEnabled bool               `json:"withdrawals_enabled"`
	AvailableUSD       float64            `json:"available_usd"`
	ReservedUSD        float64            `json:"reserved_usd"`
	MinRedeemUSD       float64            `json:"min_redeem_usd"`
}

type redeemReferralRequest struct {
	// AmountUSD <= 0 redeems the whole available balance.
	AmountUSD float64 `json:"amount_usd"`
}

type redeemReferralResponse struct {
	RedeemedUSD float64 `json:"redeemed_usd"`
}
