package application

import (
	"context"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

type BotUseCase struct {
	tg       ports.TelegramSender
	health   ports.HealthRepository
	messages ports.UserMessageRepository
}

func NewBotUseCase(tg ports.TelegramSender, health ports.HealthRepository, messages ports.UserMessageRepository) *BotUseCase {
	return &BotUseCase{tg: tg, health: health, messages: messages}
}

func (u *BotUseCase) HandleIncomingMessage(ctx context.Context, message domain.UserMessage) error {
	if err := u.messages.Create(ctx, message); err != nil {
		return err
	}

	if message.IsCommand && strings.EqualFold(message.Command, "/start") {
		return u.HandleStart(ctx, message.ChatID)
	}

	if strings.EqualFold(message.MessageText, "/start") {
		return u.HandleStart(ctx, message.ChatID)
	}

	return nil
}

func (u *BotUseCase) HandleStart(ctx context.Context, chatID int64) error {
	if err := u.health.Ping(ctx); err != nil {
		return u.tg.SendMessage(chatID, "Bot is running, but database is unreachable.")
	}

	return u.tg.SendMessage(chatID, "Welcome to Agentic SMM Bot. DB connection is healthy.")
}
