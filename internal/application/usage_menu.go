package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// cbUsage is the usage period choice (payload "day"|"week"|"month"|"total").
const cbUsage = "usage"

var usagePeriods = []string{"day", "week", "month", "total"}

// ensureCredit tells the user (and returns false) when their remaining
// credit doesn't cover estimateUSD; storage errors are returned as err.
func (u *BotUseCase) ensureCredit(ctx context.Context, chatID int64, lang i18n.Language, userID int64, estimateUSD float64) (bool, error) {
	err := requireCredit(ctx, u.accounts, userID, estimateUSD)
	if err == nil {
		return true, nil
	}
	var insufficient *domain.InsufficientCreditError
	if errors.As(err, &insufficient) {
		msg := i18n.T(lang, "credit.insufficient", formatCostUSD(insufficient.BalanceUSD), formatCostUSD(insufficient.RequiredUSD))
		rows := [][]ports.InlineButton{{{Text: i18n.T(lang, "menu.buy_credit"), CallbackData: cbBuy + ":" + buyMenuOption}}}
		return false, u.tg.SendMessageWithInlineKeyboard(chatID, msg, rows)
	}
	return false, err
}

// HandleUsageButton shows the usage period picker.
func (u *BotUseCase) HandleUsageButton(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	rows := make([][]ports.InlineButton, 0, len(usagePeriods))
	for _, period := range usagePeriods {
		rows = append(rows, []ports.InlineButton{{
			Text:         i18n.T(lang, "usage.period."+period),
			CallbackData: fmt.Sprintf("%s:%s", cbUsage, period),
		}})
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "usage.choose"), rows)
}

// sendUsage computes and sends the user's spend for the chosen period,
// along with their remaining credit.
func (u *BotUseCase) sendUsage(ctx context.Context, chatID int64, tgUser TelegramUser, period string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	var summary domain.UsageSummary
	switch period {
	case "day", "week", "month", "total":
		if u.usage == nil {
			summary = domain.UsageSummary{UserID: user.ID}
			break
		}
		report, err := u.usage.Report(ctx, user.ID, usageBounds(time.Now()))
		if err != nil {
			return err
		}
		summary = map[string]domain.UsageSummary{"day": report.Day, "week": report.Week, "month": report.Month, "total": report.Total}[period]
	default:
		return fmt.Errorf("invalid usage period: %q", period)
	}

	var b strings.Builder
	b.WriteString(i18n.T(lang, "usage.title", i18n.T(lang, "usage.period."+period)))
	b.WriteString("\n\n")
	if len(summary.ByKind) == 0 {
		b.WriteString(i18n.T(lang, "usage.none"))
		b.WriteString("\n")
	}
	for _, k := range summary.ByKind {
		b.WriteString(i18n.T(lang, "usage.line", i18n.T(lang, "usage.kind."+k.Kind), k.Count, formatCostUSD(k.CostUSD)))
		b.WriteString("\n")
	}
	b.WriteString("\n")
	b.WriteString(i18n.T(lang, "usage.total", formatCostUSD(summary.TotalUSD)))
	if u.accounts != nil {
		if acct, err := u.accounts.Get(ctx, user.ID); err == nil {
			b.WriteString("\n")
			b.WriteString(i18n.T(lang, "usage.credit", formatCostUSD(acct.CreditBalanceUSD)))
		}
	}
	return u.tg.SendMessage(chatID, b.String())
}
