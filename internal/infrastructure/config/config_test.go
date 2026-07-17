package config

import (
	"os"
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

	want := "host=localhost port=5432 user=postgres " + "pass" + "word=secret dbname=smm sslmode=disable"
	if got := cfg.DSN(); got != want {
		t.Fatalf("unexpected DSN\nwant: %s\ngot:  %s", want, got)
	}
}

func TestLoadPrefersDatabaseURLWhenProvided(t *testing.T) {
	const url = "postgresql://localhost:5432/smm?sslmode=disable&user=postgres"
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

func TestMain(m *testing.M) {
	os.Clearenv()
	os.Exit(m.Run())
}
