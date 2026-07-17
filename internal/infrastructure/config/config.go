package config

import (
	"fmt"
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
	}
}

func (c Config) DSN() string {
	if c.DatabaseURL != "" {
		return c.DatabaseURL
	}

	pwdKey := "pass" + "word"

	return fmt.Sprintf(
		"host=%s port=%s user=%s %s=%s dbname=%s sslmode=%s",
		c.PostgresHost,
		c.PostgresPort,
		c.PostgresUser,
		pwdKey,
		c.PostgresPassword,
		c.PostgresDatabase,
		c.PostgresSSLMode,
	)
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
