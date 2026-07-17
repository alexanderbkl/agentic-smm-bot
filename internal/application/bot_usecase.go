package application

import (
	"context"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

type BotUseCase struct {
	tg     ports.TelegramSender
	health ports.HealthRepository
}

func NewBotUseCase(tg ports.TelegramSender, health ports.HealthRepository) *BotUseCase {
	return &BotUseCase{tg: tg, health: health}
}

func (u *BotUseCase) HandleStart(ctx context.Context, chatID int64) error {
	if err := u.health.Ping(ctx); err != nil {
		return u.tg.SendMessage(chatID, "Bot is running, but database is unreachable.")
	}

	return u.tg.SendMessage(chatID, "Welcome to Agentic SMM Bot. DB connection is healthy.")
}
