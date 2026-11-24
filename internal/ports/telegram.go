package ports

// InlineButton is a single inline keyboard button shown under a message.
type InlineButton struct {
	Text         string
	CallbackData string
	// URL, when set, makes the button open a link instead of sending a callback.
	URL string
}

type TelegramSender interface {
	SendMessage(chatID int64, text string) error
	SendMessageWithKeyboard(chatID int64, text string, buttons []string) error
	// SendMessageWithInlineKeyboard sends text along with an inline keyboard,
	// one row per slice entry, useful for callback-driven menus.
	SendMessageWithInlineKeyboard(chatID int64, text string, rows [][]InlineButton) error
	// SendPhotoWithInlineKeyboard sends raw image bytes as a photo message
	// with a caption and inline keyboard, used to deliver generated images
	// with their Keep/Delete/Discard actions.
	SendPhotoWithInlineKeyboard(chatID int64, photo []byte, filename string, caption string, rows [][]InlineButton) error
	// SendVideoWithInlineKeyboard sends raw video bytes as a video message
	// with a caption and inline keyboard, used to deliver generated videos
	// with their Keep/Delete/Discard actions.
	SendVideoWithInlineKeyboard(chatID int64, video []byte, filename string, caption string, rows [][]InlineButton) error
	// SendDocumentWithInlineKeyboard sends raw file bytes as a document
	// message with a caption and inline keyboard, used to deliver caption
	// files (SRT/VTT) and other video attachments.
	SendDocumentWithInlineKeyboard(chatID int64, document []byte, filename string, caption string, rows [][]InlineButton) error
	// AnswerCallbackQuery acknowledges a callback query, optionally showing a
	// short toast to the user, and stops the client-side loading spinner.
	AnswerCallbackQuery(callbackID string, text string) error
	// EditMessageWithInlineKeyboard replaces the text and inline keyboard
	// of a message the bot sent, used for in-place settings toggles.
	EditMessageWithInlineKeyboard(chatID int64, messageID int, text string, rows [][]InlineButton) error
	// DeleteMessage removes a message from the chat.
	DeleteMessage(chatID int64, messageID int) error
	// DownloadFile fetches the raw bytes of a file the user uploaded
	// (e.g. a photo), identified by the Telegram file_id from the
	// incoming message, so it can be handed to an ImageProvider.
	DownloadFile(fileID string) ([]byte, error)
	// SendStarsInvoice sends a Telegram Stars (XTR) invoice for the given
	// number of stars; payload is echoed back in the payment updates.
	SendStarsInvoice(chatID int64, title, description, payload string, stars int) error
	// AnswerPreCheckoutQuery approves or rejects a pending payment.
	AnswerPreCheckoutQuery(queryID string, ok bool, errorMessage string) error
}
