package ports

// InlineButton is a single inline keyboard button shown under a message.
type InlineButton struct {
	Text         string
	CallbackData string
}

type TelegramSender interface {
	SendMessage(chatID int64, text string) error
	SendMessageWithKeyboard(chatID int64, text string, buttons []string) error
	// SendMessageWithInlineKeyboard sends text along with an inline keyboard,
	// one row per slice entry, useful for callback-driven menus.
	SendMessageWithInlineKeyboard(chatID int64, text string, rows [][]InlineButton) error
	// AnswerCallbackQuery acknowledges a callback query, optionally showing a
	// short toast to the user, and stops the client-side loading spinner.
	AnswerCallbackQuery(callbackID string, text string) error
}
