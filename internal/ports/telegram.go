package ports

type TelegramSender interface {
	SendMessage(chatID int64, text string) error
}
