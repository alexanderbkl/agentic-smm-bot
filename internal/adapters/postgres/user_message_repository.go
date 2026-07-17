package postgres

import (
	"context"
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/model"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/query"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type UserMessageRepository struct {
	db *gorm.DB
}

func NewUserMessageRepository(db *gorm.DB) *UserMessageRepository {
	return &UserMessageRepository{db: db}
}

func (r *UserMessageRepository) Create(ctx context.Context, message domain.UserMessage) error {
	q := query.Use(r.db)

	row := &model.UserMessage{
		TelegramUpdateID:  message.TelegramUpdateID,
		TelegramMessageID: message.TelegramMessageID,
		ChatID:            message.ChatID,
		TelegramUserID:    message.TelegramUserID,
		Username:          message.Username,
		FirstName:         message.FirstName,
		LastName:          message.LastName,
		LanguageCode:      message.LanguageCode,
		IsBot:             message.IsBot,
		MessageText:       message.MessageText,
		MessageEntities:   message.MessageEntities,
		IsCommand:         message.IsCommand,
		Command:           message.Command,
		Metadata:          message.Metadata,
		MessageDate:       message.MessageDate,
	}

	err := q.WithContext(ctx).UserMessage.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "chat_id"},
			{Name: "telegram_message_id"},
		},
		DoNothing: true,
	}).Create(row)
	if err != nil {
		return fmt.Errorf("create user message: %w", err)
	}

	return nil
}
