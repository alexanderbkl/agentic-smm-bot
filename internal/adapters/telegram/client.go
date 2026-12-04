package telegram

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
	"github.com/alexanderbkl/agentic-smm-bot/internal/textlimit"
)

type Client struct {
	bot *tgbotapi.BotAPI
}

func NewClient(token string, debug bool) (*Client, error) {
	bot, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		return nil, fmt.Errorf("create telegram client: %w", err)
	}
	bot.Debug = debug
	return &Client{bot: bot}, nil
}

// BotUsername returns the bot's @username (without the @), used to build
// referral deeplinks.
func (c *Client) BotUsername() string { return c.bot.Self.UserName }

func (c *Client) SendMessage(chatID int64, text string) error {
	msg := tgbotapi.NewMessage(chatID, textlimit.TruncateUTF16(text, textlimit.TelegramMessage))
	_, err := c.bot.Send(msg)
	if err != nil {
		return fmt.Errorf("send telegram message: %w", err)
	}
	return nil
}

// SendMessageWithKeyboard sends text along with a persistent reply keyboard
// built from the given button labels, one button per row.
func (c *Client) SendMessageWithKeyboard(chatID int64, text string, buttons []string) error {
	msg := tgbotapi.NewMessage(chatID, textlimit.TruncateUTF16(text, textlimit.TelegramMessage))
	msg.ReplyMarkup = mainMenuKeyboard(buttons)

	if _, err := c.bot.Send(msg); err != nil {
		return fmt.Errorf("send telegram message with keyboard: %w", err)
	}
	return nil
}

// SendMessageWithInlineKeyboard sends text along with an inline keyboard
// built from the given rows of buttons.
func (c *Client) SendMessageWithInlineKeyboard(chatID int64, text string, rows [][]ports.InlineButton) error {
	msg := tgbotapi.NewMessage(chatID, textlimit.TruncateUTF16(text, textlimit.TelegramMessage))
	msg.ReplyMarkup = inlineKeyboardMarkup(rows)

	if _, err := c.bot.Send(msg); err != nil {
		return fmt.Errorf("send telegram message with inline keyboard: %w", err)
	}
	return nil
}

// SendPhotoWithInlineKeyboard sends raw image bytes as a photo message with
// a caption and inline keyboard attached, used to deliver generated images
// alongside their Keep/Delete/Discard actions.
func (c *Client) SendPhotoWithInlineKeyboard(chatID int64, photo []byte, filename string, caption string, rows [][]ports.InlineButton) error {
	msg := tgbotapi.NewPhoto(chatID, tgbotapi.FileBytes{Name: filename, Bytes: photo})
	msg.Caption = textlimit.TruncateUTF16(caption, textlimit.TelegramMediaCaption)
	msg.ReplyMarkup = inlineKeyboardMarkup(rows)

	if _, err := c.bot.Send(msg); err != nil {
		return fmt.Errorf("send telegram photo with inline keyboard: %w", err)
	}
	return nil
}

// SendVideoWithInlineKeyboard sends raw video bytes as a video message with
// a caption and inline keyboard attached, used to deliver generated videos
// alongside their Keep/Delete/Discard actions.
func (c *Client) SendVideoWithInlineKeyboard(chatID int64, video []byte, filename string, caption string, rows [][]ports.InlineButton) error {
	msg := tgbotapi.NewVideo(chatID, tgbotapi.FileBytes{Name: filename, Bytes: video})
	msg.Caption = textlimit.TruncateUTF16(caption, textlimit.TelegramMediaCaption)
	msg.ReplyMarkup = inlineKeyboardMarkup(rows)
	msg.SupportsStreaming = true

	if _, err := c.bot.Send(msg); err != nil {
		return fmt.Errorf("send telegram video with inline keyboard: %w", err)
	}
	return nil
}

// SendDocumentWithInlineKeyboard sends raw file bytes as a document message
// with a caption and inline keyboard attached, used for Video Studio caption
// files and oversized clips that cannot be sent as video messages.
func (c *Client) SendDocumentWithInlineKeyboard(chatID int64, document []byte, filename string, caption string, rows [][]ports.InlineButton) error {
	msg := tgbotapi.NewDocument(chatID, tgbotapi.FileBytes{Name: filename, Bytes: document})
	msg.Caption = textlimit.TruncateUTF16(caption, textlimit.TelegramMediaCaption)
	msg.ReplyMarkup = inlineKeyboardMarkup(rows)

	if _, err := c.bot.Send(msg); err != nil {
		return fmt.Errorf("send telegram document with inline keyboard: %w", err)
	}
	return nil
}

// AnswerCallbackQuery acknowledges a callback query so Telegram stops
// showing the loading spinner on the tapped button.
func (c *Client) AnswerCallbackQuery(callbackID string, text string) error {
	callback := tgbotapi.NewCallback(callbackID, text)
	if _, err := c.bot.Request(callback); err != nil {
		return fmt.Errorf("answer telegram callback query: %w", err)
	}
	return nil
}

// EditMessageWithInlineKeyboard replaces the text and inline keyboard of a
// message. Telegram's "message is not modified" (same text and keyboard) is
// not an error for callers.
func (c *Client) EditMessageWithInlineKeyboard(chatID int64, messageID int, text string, rows [][]ports.InlineButton) error {
	edit := tgbotapi.NewEditMessageTextAndMarkup(chatID, messageID,
		textlimit.TruncateUTF16(text, textlimit.TelegramMessage), inlineKeyboard(rows))
	if _, err := c.bot.Request(edit); err != nil {
		if strings.Contains(err.Error(), "message is not modified") {
			return nil
		}
		return fmt.Errorf("edit telegram message: %w", err)
	}
	return nil
}

// DeleteMessage removes a message from the chat.
func (c *Client) DeleteMessage(chatID int64, messageID int) error {
	if _, err := c.bot.Request(tgbotapi.NewDeleteMessage(chatID, messageID)); err != nil {
		return fmt.Errorf("delete telegram message: %w", err)
	}
	return nil
}

// DownloadFile resolves fileID to its temporary Telegram CDN URL and
// downloads its raw bytes, used to fetch photos the user uploaded (e.g. for
// the "generate from examples"/"edit image" flows).
func (c *Client) DownloadFile(fileID string) ([]byte, error) {
	url, err := c.bot.GetFileDirectURL(fileID)
	if err != nil {
		return nil, fmt.Errorf("resolve telegram file url: %w", err)
	}

	resp, err := http.Get(url)
	if err != nil {
		return nil, fmt.Errorf("download telegram file: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("download telegram file: unexpected status %d", resp.StatusCode)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read telegram file body: %w", err)
	}
	return data, nil
}

// SendStarsInvoice sends an invoice in Telegram Stars (currency XTR, no
// provider token).
func (c *Client) SendStarsInvoice(chatID int64, title, description, payload string, stars int) error {
	invoice := tgbotapi.NewInvoice(chatID, title, description, payload, "", "", "XTR",
		[]tgbotapi.LabeledPrice{{Label: title, Amount: stars}})
	if _, err := c.bot.Send(invoice); err != nil {
		return fmt.Errorf("send stars invoice: %w", err)
	}
	return nil
}

func (c *Client) AnswerPreCheckoutQuery(queryID string, ok bool, errorMessage string) error {
	cfg := tgbotapi.PreCheckoutConfig{PreCheckoutQueryID: queryID, OK: ok, ErrorMessage: errorMessage}
	if _, err := c.bot.Request(cfg); err != nil {
		return fmt.Errorf("answer pre-checkout query: %w", err)
	}
	return nil
}

// inlineKeyboardMarkup returns nil when there are no buttons, so callers can
// assign it straight to ReplyMarkup. An empty InlineKeyboardMarkup marshals to
// {"inline_keyboard":null}, which Telegram rejects with "field
// inline_keyboard must be of type Array" — that silently dropped every media
// message sent without buttons (e.g. the non-final images of a draft card).
func inlineKeyboardMarkup(rows [][]ports.InlineButton) *tgbotapi.InlineKeyboardMarkup {
	nonEmpty := make([][]ports.InlineButton, 0, len(rows))
	for _, row := range rows {
		if len(row) > 0 {
			nonEmpty = append(nonEmpty, row)
		}
	}
	if len(nonEmpty) == 0 {
		return nil
	}
	markup := inlineKeyboard(nonEmpty)
	return &markup
}

func inlineKeyboard(rows [][]ports.InlineButton) tgbotapi.InlineKeyboardMarkup {
	keyboardRows := make([][]tgbotapi.InlineKeyboardButton, 0, len(rows))
	for _, row := range rows {
		buttons := make([]tgbotapi.InlineKeyboardButton, 0, len(row))
		for _, btn := range row {
			if btn.URL != "" {
				buttons = append(buttons, tgbotapi.NewInlineKeyboardButtonURL(btn.Text, btn.URL))
				continue
			}
			buttons = append(buttons, tgbotapi.NewInlineKeyboardButtonData(btn.Text, btn.CallbackData))
		}
		keyboardRows = append(keyboardRows, buttons)
	}

	return tgbotapi.NewInlineKeyboardMarkup(keyboardRows...)
}

func mainMenuKeyboard(buttons []string) tgbotapi.ReplyKeyboardMarkup {
	rows := make([][]tgbotapi.KeyboardButton, 0, len(buttons))
	for _, label := range buttons {
		rows = append(rows, tgbotapi.NewKeyboardButtonRow(tgbotapi.NewKeyboardButton(label)))
	}

	keyboard := tgbotapi.NewReplyKeyboard(rows...)
	keyboard.ResizeKeyboard = true
	return keyboard
}

func (c *Client) Updates() tgbotapi.UpdatesChannel {
	updateConfig := tgbotapi.NewUpdate(0)
	updateConfig.Timeout = 60
	return c.bot.GetUpdatesChan(updateConfig)
}
