package domain

import "time"

type UserMessage struct {
	TelegramUpdateID  int64
	TelegramMessageID int64
	ChatID            int64
	TelegramUserID    int64

	Username     string
	FirstName    string
	LastName     string
	LanguageCode string
	IsBot        bool

	MessageText     string
	MessageEntities string
	IsCommand       bool
	Command         string
	Metadata        string

	MessageDate time.Time
}
