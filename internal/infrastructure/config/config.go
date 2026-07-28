package config

import (
	"net/url"
	"os"
	"strconv"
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
	DalleModel       string
	MidjourneyAPIURL string
	MidjourneyAPIKey string
	ImagesStorageDir string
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
		DalleModel:       getenv("DALLE_MODEL", "dall-e-3"),
		MidjourneyAPIURL: getenv("MIDJOURNEY_API_BASE_URL", ""),
		MidjourneyAPIKey: getenv("MIDJOURNEY_API_KEY", ""),
		ImagesStorageDir: getenv("IMAGES_STORAGE_DIR", "../images"),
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
