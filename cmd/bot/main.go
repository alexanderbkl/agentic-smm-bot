package main

import (
	"context"
	"log"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/postgres"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/telegram"
	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/config"
)

func main() {
	cfg := config.Load()
	if cfg.TelegramBotToken == "" {
		log.Fatal("TELEGRAM_BOT_TOKEN is required")
	}

	db, err := postgres.NewGormDB(cfg)
	if err != nil {
		log.Fatalf("database connection failed: %v", err)
	}

	tg, err := telegram.NewClient(cfg.TelegramBotToken, cfg.TelegramBotDebug)
	if err != nil {
		log.Fatalf("telegram client failed: %v", err)
	}

	useCase := application.NewBotUseCase(tg, postgres.NewHealthRepository(db), postgres.NewUserRepository(db))
	updates := tg.Updates()

	for update := range updates {
		if update.Message == nil {
			continue
		}

		if strings.EqualFold(update.Message.Text, "/start") {
			from := update.Message.From
			if from == nil {
				log.Printf("handle /start failed: missing sender info")
				continue
			}

			tgUser := application.TelegramUser{
				TelegramID:   from.ID,
				Username:     from.UserName,
				FirstName:    from.FirstName,
				LanguageCode: from.LanguageCode,
			}

			if err := useCase.HandleStart(context.Background(), update.Message.Chat.ID, tgUser); err != nil {
				log.Printf("handle /start failed: %v", err)
			}
		}
	}
}
