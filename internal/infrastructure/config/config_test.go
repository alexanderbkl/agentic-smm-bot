package config

import (
	"os"
	"strings"
	"testing"
)

func TestLoadUsesDefaultsAndBuildsPostgresDSN(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	t.Setenv("TELEGRAM_BOT_DEBUG", "true")
	t.Setenv("POSTGRES_HOST", "localhost")
	t.Setenv("POSTGRES_PORT", "5432")
	t.Setenv("POSTGRES_USER", "postgres")
	t.Setenv("POSTGRES_PASSWORD", "secret")
	t.Setenv("POSTGRES_DB", "smm")
	t.Setenv("POSTGRES_SSLMODE", "disable")
	t.Setenv("DATABASE_URL", "")

	cfg := Load()

	if !cfg.TelegramBotDebug {
		t.Fatalf("expected TELEGRAM_BOT_DEBUG to be true")
	}

	dsn := cfg.DSN()
	checks := []string{"localhost", "5432", "postgres", "secret", "smm", "sslmode=disable"}
	for _, expected := range checks {
		if !strings.Contains(dsn, expected) {
			t.Fatalf("expected DSN to contain %q, got %q", expected, dsn)
		}
	}
}

func TestLoadPrefersDatabaseURLWhenProvided(t *testing.T) {
	const url = "postgresql://db.local/smm?sslmode=disable"
	t.Setenv("DATABASE_URL", url)

	cfg := Load()

	if got := cfg.DSN(); got != url {
		t.Fatalf("expected DATABASE_URL to be preferred\nwant: %s\ngot:  %s", url, got)
	}
}

func TestLoadInvalidDebugFallsBackToFalse(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_DEBUG", "invalid")
	cfg := Load()
	if cfg.TelegramBotDebug {
		t.Fatal("expected TELEGRAM_BOT_DEBUG fallback to false for invalid values")
	}
}

func TestLoadLLMDefaults(t *testing.T) {
	cfg := Load()

	if cfg.LLMProvider != "openai" {
		t.Fatalf("expected default LLM_PROVIDER to be openai, got %q", cfg.LLMProvider)
	}
	if cfg.OpenAIModel != "gpt-4o" {
		t.Fatalf("expected default OPENAI_MODEL to be gpt-4o, got %q", cfg.OpenAIModel)
	}
	if cfg.AnthropicModel != "claude-opus-4-5" {
		t.Fatalf("expected default ANTHROPIC_MODEL to be claude-opus-4-5, got %q", cfg.AnthropicModel)
	}
	if cfg.GeminiModel != "gemini-2.5-pro" {
		t.Fatalf("expected default GEMINI_MODEL to be gemini-2.5-pro, got %q", cfg.GeminiModel)
	}
	if cfg.XAIModel != "grok-3" {
		t.Fatalf("expected default XAI_MODEL to be grok-3, got %q", cfg.XAIModel)
	}
}

func TestLoadLLMEnvOverrides(t *testing.T) {
	t.Setenv("LLM_PROVIDER", "gemini")
	t.Setenv("OPENAI_API_KEY", "openai-key")
	t.Setenv("OPENAI_MODEL", "gpt-test")
	t.Setenv("ANTHROPIC_API_KEY", "anthropic-key")
	t.Setenv("ANTHROPIC_MODEL", "claude-test")
	t.Setenv("GEMINI_API_KEY", "gemini-key")
	t.Setenv("GEMINI_MODEL", "gemini-test")
	t.Setenv("XAI_API_KEY", "xai-key")
	t.Setenv("XAI_MODEL", "grok-test")

	cfg := Load()

	if cfg.LLMProvider != "gemini" || cfg.OpenAIKey != "openai-key" || cfg.OpenAIModel != "gpt-test" ||
		cfg.AnthropicKey != "anthropic-key" || cfg.AnthropicModel != "claude-test" ||
		cfg.GeminiKey != "gemini-key" || cfg.GeminiModel != "gemini-test" ||
		cfg.XAIKey != "xai-key" || cfg.XAIModel != "grok-test" {
		t.Fatalf("expected LLM env overrides to be loaded, got %+v", cfg)
	}
}

func TestLoadImageDefaults(t *testing.T) {
	cfg := Load()

	if cfg.DalleModel != "dall-e-3" {
		t.Fatalf("expected default DALLE_MODEL to be dall-e-3, got %q", cfg.DalleModel)
	}
	if cfg.DalleImageSize != "1024x1024" {
		t.Fatalf("expected default DALLE_IMAGE_SIZE to be 1024x1024, got %q", cfg.DalleImageSize)
	}
	if cfg.ImagesStorageDir != "../images" {
		t.Fatalf("expected default IMAGES_STORAGE_DIR to be ../images, got %q", cfg.ImagesStorageDir)
	}
}

func TestLoadImageEnvOverrides(t *testing.T) {
	t.Setenv("DALLE_MODEL", "dall-e-test")
	t.Setenv("DALLE_IMAGE_SIZE", "1024x1792")
	t.Setenv("IMAGES_STORAGE_DIR", "/tmp/custom-images")

	cfg := Load()

	if cfg.DalleModel != "dall-e-test" || cfg.DalleImageSize != "1024x1792" || cfg.ImagesStorageDir != "/tmp/custom-images" {
		t.Fatalf("expected image env overrides to be loaded, got %+v", cfg)
	}
}

func TestLoadVideoDefaults(t *testing.T) {
	cfg := Load()

	if cfg.WanVideoModel != "fal-ai/wan-25-preview/image-to-video" {
		t.Fatalf("expected default WAN_VIDEO_MODEL, got %q", cfg.WanVideoModel)
	}
	if cfg.WanVideoResolution != "720p" {
		t.Fatalf("expected default WAN_VIDEO_RESOLUTION to be 720p, got %q", cfg.WanVideoResolution)
	}
	if cfg.WanVideoDuration != "5" {
		t.Fatalf("expected default WAN_VIDEO_DURATION to be 5, got %q", cfg.WanVideoDuration)
	}
	if cfg.VideosStorageDir != "../videos" {
		t.Fatalf("expected default VIDEOS_STORAGE_DIR to be ../videos, got %q", cfg.VideosStorageDir)
	}
}

func TestLoadVideoEnvOverrides(t *testing.T) {
	t.Setenv("FAL_KEY", "fal-key")
	t.Setenv("WAN_VIDEO_MODEL", "fal-ai/wan-test")
	t.Setenv("WAN_VIDEO_RESOLUTION", "1080p")
	t.Setenv("WAN_VIDEO_DURATION", "10")
	t.Setenv("VIDEOS_STORAGE_DIR", "/tmp/custom-videos")

	cfg := Load()

	if cfg.FalAPIKey != "fal-key" || cfg.WanVideoModel != "fal-ai/wan-test" ||
		cfg.WanVideoResolution != "1080p" || cfg.WanVideoDuration != "10" ||
		cfg.VideosStorageDir != "/tmp/custom-videos" {
		t.Fatalf("expected video env overrides to be loaded, got %+v", cfg)
	}
}

func TestMain(m *testing.M) {
	os.Clearenv()
	os.Exit(m.Run())
}
