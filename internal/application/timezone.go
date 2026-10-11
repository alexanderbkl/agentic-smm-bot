package application

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// cbTimezone is the timezone picker choice (payload: index into
// domain.Timezones).
const cbTimezone = "tz"

// timezonePicker renders the timezone choices, two per row.
func timezonePicker() [][]ports.InlineButton {
	var rows [][]ports.InlineButton
	for i, tz := range domain.Timezones {
		btn := ports.InlineButton{Text: tz.Label, CallbackData: fmt.Sprintf("%s:%d", cbTimezone, i)}
		if i%2 == 0 {
			rows = append(rows, []ports.InlineButton{btn})
		} else {
			rows[len(rows)-1] = append(rows[len(rows)-1], btn)
		}
	}
	return rows
}

// userTimezone returns the user's stored timezone name ("" if unset or
// accounts aren't configured).
func (u *BotUseCase) userTimezone(ctx context.Context, userID int64) (string, error) {
	if u.accounts == nil {
		return "", nil
	}
	acct, err := u.accounts.Get(ctx, userID)
	if err != nil {
		return "", err
	}
	return acct.Timezone, nil
}

// HandleTimezoneButton shows the current timezone and the picker.
func (u *BotUseCase) HandleTimezoneButton(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	current, err := u.userTimezone(ctx, user.ID)
	if err != nil {
		return err
	}
	text := i18n.T(lang, "timezone.choose")
	if current != "" {
		text = i18n.T(lang, "timezone.current", current) + "\n\n" + text
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, text, timezonePicker())
}

// setTimezone stores the timezone picked from the list.
func (u *BotUseCase) setTimezone(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	idx, convErr := strconv.Atoi(payload)
	opt, ok := domain.TimezoneByIndex(idx)
	if convErr != nil || !ok || u.accounts == nil {
		return u.tg.SendMessage(chatID, i18n.T(lang, "timezone.invalid"))
	}
	if err := u.accounts.SetTimezone(ctx, user.ID, opt.Name); err != nil {
		return err
	}
	now := time.Now().In(domain.LoadTimezone(opt.Name)).Format("2006-01-02 15:04")
	return u.tg.SendMessage(chatID, i18n.T(lang, "timezone.set", opt.Name, now))
}
