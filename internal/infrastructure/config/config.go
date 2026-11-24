package config

import (
	"net/url"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	TelegramBotToken string
	TelegramBotDebug bool
	PostgresHost     string
	PostgresPort     string
	PostgresUser     string
	PostgresPassword string
	PostgresDatabase string
	PostgresSSLMode  string
	DatabaseURL      string
	LLMProvider      string
	OpenAIKey        string
	OpenAIModel      string
	AnthropicKey     string
	AnthropicModel   string
	GeminiKey        string
	GeminiModel      string
	XAIKey           string
	XAIModel         string
	ImageModel       string
	DalleImageSize   string
	ImagesStorageDir string
	// DisplayImageProviderName overrides the human-friendly provider name
	// shown in Telegram UI text/buttons (e.g. "🎨 Generated with %s") that
	// would otherwise hardcode "DALL-E", so operators can swap the
	// configured ports.ImageProvider (e.g. to "gpt-image-2") without a
	// code change. Empty means fall back to the built-in default per
	// provider.
	DisplayImageProviderName string

	FalAPIKey          string
	WanVideoModel      string
	WanVideoResolution string
	WanVideoDuration   string
	VideosStorageDir   string

	// Video Studio (long-form uploads, automatic captions and shorts).
	VideoProjectsStorageDir string
	VideoForgeScript        string
	VideoForgePython        string
	WhisperCLIPath          string
	WhisperModelsDir        string
	WhisperENModel          string
	WhisperMultiModel       string
	WhisperThreads          string
	// AIConsoleTelegramIDs restricts the "Talk to AI" console. Empty falls
	// back to AdminTelegramIDs.
	AIConsoleTelegramIDs []int64
	VideoForgeFontsDir   string
	VideoMaxUploadMB     int64
	// VideoVisionProvider picks the cheap multimodal model that ranks
	// shorts from frame grids: "gemini", "openai", "none", or empty for
	// auto (Gemini when GEMINI_API_KEY is set, else OpenAI, else the main
	// LLM). VideoVisionModel overrides the provider's default
	// (gemini-2.5-flash-lite / gpt-4o-mini).
	VideoVisionProvider string
	VideoVisionModel    string

	InstagramAPIVersion string
	LinkedInAPIVersion  string

	// TikTok Login Kit / Content Posting API app credentials, from the
	// TikTok developer portal. TikTokRedirectURI must exactly match a
	// Redirect URI registered for the app and point at cmd/webapi's
	// /oauth/tiktok/callback (e.g. https://api.example.com/oauth/tiktok/callback).
	TikTokClientKey    string
	TikTokClientSecret string
	TikTokRedirectURI  string
	// TikTokStateSecret signs the OAuth state parameter; defaults to
	// JWTSecret when unset.
	TikTokStateSecret string

	// LinkedIn OAuth 2.0 (Sign In with LinkedIn using OpenID Connect +
	// Share on LinkedIn) app credentials, from the LinkedIn developer
	// portal. LinkedInRedirectURI must exactly match an authorized
	// redirect URL of the app and point at cmd/webapi's
	// /oauth/linkedin/callback.
	LinkedInClientID     string
	LinkedInClientSecret string
	LinkedInRedirectURI  string
	// LinkedInStateSecret signs the OAuth state parameter; defaults to
	// JWTSecret when unset.
	LinkedInStateSecret string

	// ContactEmail and ContactTelegram tell users how to reach the
	// developer, e.g. to be added as testers of the Meta app.
	ContactEmail    string
	ContactTelegram string

	// Stripe card top-ups. Empty StripeSecretKey disables card checkout
	// and leaves Telegram Stars as the only payment rail.
	StripeSecretKey     string
	StripeWebhookSecret string
	StripeCurrency      string

	S3Bucket        string
	S3Region        string
	S3Endpoint      string
	S3PublicBaseURL string
	S3AccessKeyID   string
	S3SecretKey     string
	S3UsePathStyle  bool

	// WebUIBaseURL is the origin of the Next.js web frontend (e.g.
	// "https://app.example.com"), used to build the one-time "Web UI
	// Login" link sent by BotUseCase.HandleWebLoginButton. Empty disables
	// the feature (see MenuKeyWebLogin).
	WebUIBaseURL string
	// WebAPIPort is the TCP port cmd/webapi listens on.
	WebAPIPort string
	// JWTSecret signs/verifies the web frontend's session tokens (see
	// internal/adapters/auth). Required for cmd/webapi to start.
	JWTSecret string
	// WebAPICORSOrigin sets the Access-Control-Allow-Origin the httpapi
	// layer returns, so the Next.js dev/prod origin can call the API from
	// a browser. Empty disables CORS headers.
	WebAPICORSOrigin string
	// AdminTelegramIDs (ADMIN_TELEGRAM_IDS, comma-separated Telegram user
	// IDs) lists users who always have the admin role, in addition to rows
	// with users.role = 'admin'. Admins can list users and set credit.
	AdminTelegramIDs []int64
}

func Load() Config {
	return Config{
		TelegramBotToken: getenv("TELEGRAM_BOT_TOKEN", ""),
		TelegramBotDebug: mustParseBool(getenv("TELEGRAM_BOT_DEBUG", "false")),
		PostgresHost:     getenv("POSTGRES_HOST", "localhost"),
		PostgresPort:     getenv("POSTGRES_PORT", "5432"),
		PostgresUser:     getenv("POSTGRES_USER", "postgres"),
		PostgresPassword: getenv("POSTGRES_PASSWORD", "postgres"),
		PostgresDatabase: getenv("POSTGRES_DB", "agentic_smm_bot"),
		PostgresSSLMode:  getenv("POSTGRES_SSLMODE", "disable"),
		DatabaseURL:      getenv("DATABASE_URL", ""),
		LLMProvider:      getenv("LLM_PROVIDER", "openai"),
		OpenAIKey:        getenv("OPENAI_API_KEY", ""),
		OpenAIModel:      getenv("OPENAI_MODEL", "gpt-4o"),
		AnthropicKey:     getenv("ANTHROPIC_API_KEY", ""),
		AnthropicModel:   getenv("ANTHROPIC_MODEL", "claude-opus-4-5"),
		GeminiKey:        getenv("GEMINI_API_KEY", ""),
		GeminiModel:      getenv("GEMINI_MODEL", "gemini-2.5-pro"),
		XAIKey:           getenv("XAI_API_KEY", ""),
		XAIModel:         getenv("XAI_MODEL", "grok-3"),
		ImageModel:       getenv("IMAGE_MODEL", "dall-e-3"),
		// DalleImageSize defaults to the original square "1024x1024" to
		// keep existing behavior/cost unchanged. Set DALLE_IMAGE_SIZE to
		// the portrait "1024x1792" if you plan to generate Wan 2.5
		// videos from these images: Wan 2.5's image-to-video endpoint has
		// no aspect_ratio input, so a 9:16 Reel/Short requires a portrait
		// base image.
		DalleImageSize:   getenv("DALLE_IMAGE_SIZE", "1024x1024"),
		ImagesStorageDir: getenv("IMAGES_STORAGE_DIR", "../images"),
		// DISPLAY_IMAGE_PROVIDER_NAME lets operators rebrand the UI label
		// used for generated-image messages without a code change (e.g.
		// when IMAGE_MODEL is set to "gpt-image-2").
		DisplayImageProviderName: getenv("DISPLAY_IMAGE_PROVIDER_NAME", ""),

		FalAPIKey: getenv("FAL_KEY", ""),
		// WanVideoModel is fal.ai's Wan 2.5 image-to-video model endpoint id.
		WanVideoModel: getenv("WAN_VIDEO_MODEL", "fal-ai/wan-25-preview/image-to-video"),
		// WanVideoResolution is one of "480p" | "720p" | "1080p".
		WanVideoResolution: getenv("WAN_VIDEO_RESOLUTION", "720p"),
		// WanVideoDuration is one of "5" | "10" (seconds).
		WanVideoDuration: getenv("WAN_VIDEO_DURATION", "5"),
		VideosStorageDir: getenv("VIDEOS_STORAGE_DIR", "../videos"),

		VideoProjectsStorageDir: getenv("VIDEO_PROJECTS_STORAGE_DIR", "../videos/projects"),
		VideoForgeScript:        getenv("VIDEOFORGE_SCRIPT", "tools/videoforge/vf"),
		VideoForgePython:        getenv("VIDEOFORGE_PYTHON", "python3"),
		WhisperCLIPath:          getenv("WHISPER_CLI_PATH", "/usr/tests/video-lab/tools/src/build/bin/whisper-cli"),
		WhisperModelsDir:        getenv("WHISPER_MODELS_DIR", "/usr/tests/video-lab/models"),
		WhisperENModel:          getenv("WHISPER_EN_MODEL", ""),
		WhisperMultiModel:       getenv("WHISPER_MULTI_MODEL", ""),
		WhisperThreads:          getenv("WHISPER_THREADS", ""),
		AIConsoleTelegramIDs:    parseInt64List(getenv("AI_CONSOLE_TELEGRAM_IDS", "")),
		VideoForgeFontsDir:      getenv("VIDEOFORGE_FONTS_DIR", "/usr/share/fonts/truetype/dejavu"),
		VideoMaxUploadMB:        parseInt64Default(getenv("VIDEO_MAX_UPLOAD_MB", "1024"), 1024),
		VideoVisionProvider:     getenv("VIDEO_VISION_PROVIDER", ""),
		VideoVisionModel:        getenv("VIDEO_VISION_MODEL", ""),

		InstagramAPIVersion: getenv("INSTAGRAM_API_VERSION", "v19.0"),
		LinkedInAPIVersion:  getenv("LINKEDIN_API_VERSION", ""),

		TikTokClientKey:    getenv("TIKTOK_CLIENT_KEY", ""),
		TikTokClientSecret: getenv("TIKTOK_CLIENT_SECRET", ""),
		TikTokRedirectURI:  getenv("TIKTOK_REDIRECT_URI", ""),
		TikTokStateSecret:  getenv("TIKTOK_STATE_SECRET", getenv("JWT_SECRET", "")),

		LinkedInClientID:     getenv("LINKEDIN_CLIENT_ID", ""),
		LinkedInClientSecret: getenv("LINKEDIN_CLIENT_SECRET", ""),
		LinkedInRedirectURI:  getenv("LINKEDIN_REDIRECT_URI", ""),
		LinkedInStateSecret:  getenv("LINKEDIN_STATE_SECRET", getenv("JWT_SECRET", "")),

		ContactEmail:    getenv("CONTACT_EMAIL", "asederado@gmail.com"),
		ContactTelegram: getenv("CONTACT_TELEGRAM", "codingtheworldonelineatatime"),

		StripeSecretKey:     getenv("STRIPE_SECRET_KEY", ""),
		StripeWebhookSecret: getenv("STRIPE_WEBHOOK_SECRET", ""),
		StripeCurrency:      getenv("STRIPE_CURRENCY", "usd"),

		S3Bucket:        getenv("S3_BUCKET", ""),
		S3Region:        getenv("S3_REGION", ""),
		S3Endpoint:      getenv("S3_ENDPOINT", ""),
		S3PublicBaseURL: getenv("S3_PUBLIC_BASE_URL", ""),
		S3AccessKeyID:   getenv("S3_ACCESS_KEY_ID", ""),
		S3SecretKey:     getenv("S3_SECRET_ACCESS_KEY", ""),
		S3UsePathStyle:  mustParseBool(getenv("S3_USE_PATH_STYLE", "false")),

		WebUIBaseURL:     getenv("WEB_UI_BASE_URL", ""),
		WebAPIPort:       getenv("WEB_API_PORT", "8080"),
		JWTSecret:        getenv("JWT_SECRET", ""),
		WebAPICORSOrigin: getenv("WEB_API_CORS_ORIGIN", ""),
		AdminTelegramIDs: parseInt64List(getenv("ADMIN_TELEGRAM_IDS", "")),
	}
}

func (c Config) DSN() string {
	if c.DatabaseURL != "" {
		return c.DatabaseURL
	}

	return "postgresql://" +
		url.QueryEscape(c.PostgresUser) + ":" +
		url.QueryEscape(c.PostgresPassword) + "@" +
		c.PostgresHost + ":" +
		c.PostgresPort + "/" +
		url.QueryEscape(c.PostgresDatabase) +
		"?sslmode=" + url.QueryEscape(c.PostgresSSLMode)
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func mustParseBool(value string) bool {
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false
	}
	return parsed
}

func parseInt64Default(value string, fallback int64) int64 {
	if parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64); err == nil && parsed > 0 {
		return parsed
	}
	return fallback
}

// parseInt64List parses a comma-separated list of integers, skipping blank
// or invalid entries.
func parseInt64List(value string) []int64 {
	var out []int64
	for _, part := range strings.Split(value, ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil {
			out = append(out, id)
		}
	}
	return out
}
