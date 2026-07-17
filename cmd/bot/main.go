package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/postgres"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/telegram"
	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/config"
	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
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

	useCase := application.NewBotUseCase(
		tg,
		postgres.NewHealthRepository(db),
		postgres.NewUserRepository(db),
		postgres.NewUserMessageRepository(db),
	)
	updates := tg.Updates()

	for update := range updates {
		if update.Message == nil {
			continue
		}

		storeMessage(useCase, update)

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
		} else {
			if err := useCase.HandleMessageResponse(context.Background(), update.Message.Chat.ID, fmt.Sprintf("Could not get a valid response for: %s", update.Message.Text)); err != nil {
				log.Printf("handle message response failed: %v", err)
			}
		}
	}
}

func storeMessage(useCase *application.BotUseCase, update tgbotapi.Update) {
	message := toDomainMessage(update)
	if err := useCase.HandleIncomingMessage(context.Background(), message); err != nil {
		log.Printf("store message failed: %v", err)
	}
}
func toDomainMessage(update tgbotapi.Update) domain.UserMessage {
	msg := update.Message
	text := msg.Text
	if text == "" {
		text = msg.Caption
	}
	if text == "" {
		text = "[non-text message]"
	}

	entities := "[]"
	if len(msg.Entities) > 0 {
		if raw, err := json.Marshal(msg.Entities); err == nil {
			entities = string(raw)
		}
	}

	metadata := map[string]interface{}{
		"chat_type": msg.Chat.Type,
	}
	if msg.Caption != "" {
		metadata["caption"] = msg.Caption
	}
	metadataJSON := "{}"
	if raw, err := json.Marshal(metadata); err == nil {
		metadataJSON = string(raw)
	}

	command := ""
	isCommand := msg.IsCommand()
	if isCommand {
		cmd := strings.TrimSpace(msg.Command())
		if cmd != "" {
			command = "/" + strings.ToLower(cmd)
		}
	}

	telegramUserID := int64(0)
	username := ""
	firstName := ""
	lastName := ""
	languageCode := ""
	isBot := false
	if msg.From != nil {
		telegramUserID = int64(msg.From.ID)
		username = msg.From.UserName
		firstName = msg.From.FirstName
		lastName = msg.From.LastName
		languageCode = msg.From.LanguageCode
		isBot = msg.From.IsBot
	}

	messageDate := time.Now().UTC()
	if msg.Time().Unix() > 0 {
		messageDate = msg.Time().UTC()
	}

	return domain.UserMessage{
		TelegramUpdateID:  int64(update.UpdateID),
		TelegramMessageID: int64(msg.MessageID),
		ChatID:            msg.Chat.ID,
		TelegramUserID:    telegramUserID,
		Username:          username,
		FirstName:         firstName,
		LastName:          lastName,
		LanguageCode:      languageCode,
		IsBot:             isBot,
		MessageText:       text,
		MessageEntities:   entities,
		IsCommand:         isCommand,
		Command:           command,
		Metadata:          metadataJSON,
		MessageDate:       messageDate,
	}
}
