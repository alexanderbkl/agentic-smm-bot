package application

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

const (
	// starsPerUSD: 850 Stars buy $10 of credit (target range 800-900).
	starsPerUSD = 85
	// minTopUpUSD / maxTopUpUSD bound a single purchase (Telegram caps an
	// invoice at 10000 Stars). The floor is deliberately low: a curious user
	// who just burned the $1 signup credit will pay $2 to keep going, but not
	// $5 to find out whether the product is worth anything.
	minTopUpUSD = 2.0
	maxTopUpUSD = 100.0

	cbBuy            = "buy"
	buyCustomOption  = "custom"
	buyMenuOption    = "menu"
	starsCurrency    = "XTR"
	fragmentStarsURL = "https://fragment.com/stars"
)

var topUpPresetsUSD = []int{2, 5, 10, 20}

// starsForUSD converts a USD credit amount into the Stars price.
func starsForUSD(usd float64) int {
	return int(math.Ceil(usd*starsPerUSD - 1e-9))
}

func validTopUpUSD(usd float64) bool {
	return !math.IsNaN(usd) && usd >= minTopUpUSD && usd <= maxTopUpUSD
}

// starsPayload encodes the purchase in the invoice payload; the amount is in
// whole cents so it round-trips exactly.
func starsPayload(userID int64, usd float64) string {
	return fmt.Sprintf("stars:%d:%d", userID, int64(math.Round(usd*100)))
}

func parseStarsPayload(payload string) (userID int64, usd float64, ok bool) {
	parts := strings.Split(payload, ":")
	if len(parts) != 3 || parts[0] != "stars" {
		return 0, 0, false
	}
	uid, err1 := strconv.ParseInt(parts[1], 10, 64)
	cents, err2 := strconv.ParseInt(parts[2], 10, 64)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	usd = float64(cents) / 100
	return uid, usd, validTopUpUSD(usd)
}

// HandleBuyCommand shows the credit top-up options (/buy).
func (u *BotUseCase) HandleBuyCommand(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	return u.sendBuyOptions(chatID, i18n.Normalize(user.PreferredLanguage))
}

// sendBuyOptions renders the top-up presets plus the Fragment link.
func (u *BotUseCase) sendBuyOptions(chatID int64, lang i18n.Language) error {
	u.buyAwaiting.Delete(chatID)
	rows := make([][]ports.InlineButton, 0, len(topUpPresetsUSD)+3)
	for _, usd := range topUpPresetsUSD {
		rows = append(rows, []ports.InlineButton{{
			Text:         i18n.T(lang, "buy.option", usd, starsForUSD(float64(usd))),
			CallbackData: fmt.Sprintf("%s:%d", cbBuy, usd),
		}})
	}
	rows = append(rows,
		[]ports.InlineButton{{Text: i18n.T(lang, "buy.custom_button", formatMinUSD()), CallbackData: cbBuy + ":" + buyCustomOption}},
		[]ports.InlineButton{{Text: i18n.T(lang, "buy.fragment_button"), URL: fragmentStarsURL}},
	)
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "buy.intro", starsForUSD(10)), rows)
}

func formatMinUSD() string { return strconv.Itoa(int(minTopUpUSD)) }

// handleBuyCallback processes "buy:*" taps.
func (u *BotUseCase) handleBuyCallback(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	if payload == buyMenuOption {
		return u.sendBuyOptions(chatID, lang)
	}
	if payload == buyCustomOption {
		u.buyAwaiting.Store(chatID, tgUser)
		return u.tg.SendMessage(chatID, i18n.T(lang, "buy.custom_prompt", formatMinUSD(), int(maxTopUpUSD)))
	}
	usd, err := strconv.ParseFloat(payload, 64)
	if err != nil || !validTopUpUSD(usd) {
		return fmt.Errorf("invalid top-up amount %q", payload)
	}
	return u.sendStarsInvoice(chatID, lang, user.ID, usd)
}

func (u *BotUseCase) sendStarsInvoice(chatID int64, lang i18n.Language, userID int64, usd float64) error {
	stars := starsForUSD(usd)
	amount := strconv.FormatFloat(usd, 'f', -1, 64)
	return u.tg.SendStarsInvoice(chatID,
		i18n.T(lang, "buy.invoice_title", amount),
		i18n.T(lang, "buy.invoice_description", amount),
		starsPayload(userID, usd), stars)
}

// handleBuyWizardText consumes the custom amount typed after "Custom amount".
func (u *BotUseCase) handleBuyWizardText(ctx context.Context, chatID int64, text string) (bool, error) {
	v, ok := u.buyAwaiting.Load(chatID)
	if !ok {
		return false, nil
	}
	tgUser := v.(TelegramUser)
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return true, fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	trimmed := strings.TrimSpace(text)
	if strings.EqualFold(trimmed, "/cancel") {
		u.buyAwaiting.Delete(chatID)
		return true, u.tg.SendMessage(chatID, i18n.T(lang, "wizard.cancelled"))
	}
	usd, parseErr := strconv.ParseFloat(strings.TrimPrefix(strings.ReplaceAll(trimmed, ",", "."), "$"), 64)
	if parseErr != nil || !validTopUpUSD(usd) {
		return true, u.tg.SendMessage(chatID, i18n.T(lang, "buy.custom_invalid", formatMinUSD(), int(maxTopUpUSD)))
	}
	u.buyAwaiting.Delete(chatID)
	return true, u.sendStarsInvoice(chatID, lang, user.ID, usd)
}

// HandlePreCheckout approves a Stars payment only if it matches an invoice
// this bot issued to the paying user.
func (u *BotUseCase) HandlePreCheckout(ctx context.Context, queryID string, tgUser TelegramUser, currency string, total int, payload string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		_ = u.tg.AnswerPreCheckoutQuery(queryID, false, i18n.T(i18n.Default, "buy.failed"))
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	if _, ok := validateStarsPayment(user.ID, currency, total, payload); !ok {
		return u.tg.AnswerPreCheckoutQuery(queryID, false, i18n.T(lang, "buy.failed"))
	}
	return u.tg.AnswerPreCheckoutQuery(queryID, true, "")
}

func validateStarsPayment(userID int64, currency string, total int, payload string) (float64, bool) {
	uid, usd, ok := parseStarsPayload(payload)
	if !ok || uid != userID || currency != starsCurrency || total != starsForUSD(usd) {
		return 0, false
	}
	return usd, true
}

// HandleSuccessfulPayment credits the purchased amount (idempotent on the
// Telegram charge ID).
func (u *BotUseCase) HandleSuccessfulPayment(ctx context.Context, chatID int64, tgUser TelegramUser, currency string, total int, payload, chargeID string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	usd, ok := validateStarsPayment(user.ID, currency, total, payload)
	if !ok || chargeID == "" {
		return fmt.Errorf("unexpected stars payment (charge %q, payload %q, total %d %s)", chargeID, payload, total, currency)
	}
	if u.accounts == nil {
		return fmt.Errorf("stars payment %q received but accounts are disabled", chargeID)
	}
	credited, err := u.accounts.AddStarPayment(ctx, user.ID, chargeID, total, usd)
	if err != nil {
		return err
	}
	if !credited {
		return nil
	}
	balance := ""
	if acct, err := u.accounts.Get(ctx, user.ID); err == nil {
		balance = formatCostUSD(acct.CreditBalanceUSD)
	}
	return u.tg.SendMessage(chatID, i18n.T(lang, "buy.success", strconv.FormatFloat(usd, 'f', 2, 64), balance))
}
