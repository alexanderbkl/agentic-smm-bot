package application

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// SetReferralRepository enables the referral program, the signup bonus and
// the referral menu button. botUsername builds the deeplink
// (https://t.me/<botUsername>?start=ref_<code>).
func (u *BotUseCase) SetReferralRepository(r ports.ReferralRepository, botUsername string) {
	u.referrals = r
	u.botUsername = strings.TrimPrefix(botUsername, "@")
}

// grantSignupBonus gives a brand-new user their one-time free credit. It is
// best-effort: a failure is logged and never blocks onboarding.
func (u *BotUseCase) grantSignupBonus(ctx context.Context, userID int64) {
	if u.referrals == nil || u.accounts == nil {
		return
	}
	if _, err := u.referrals.GrantSignupBonus(ctx, userID, domain.SignupBonusUSD); err != nil {
		log.Printf("grant signup bonus to user %d: %v", userID, err)
	}
}

// attachReferrer links a new user to the owner of a /start deeplink code.
// Best-effort and only meaningful right after the user was created.
func (u *BotUseCase) attachReferrer(ctx context.Context, userID int64, payload string) {
	code := domain.ParseReferralPayload(payload)
	if u.referrals == nil || code == "" {
		return
	}
	if _, err := u.referrals.Attach(ctx, userID, code, domain.ReferredBonusUSD); err != nil {
		log.Printf("attach referrer for user %d: %v", userID, err)
	}
}

func (u *BotUseCase) referralLink(code string) string {
	return fmt.Sprintf("https://t.me/%s?start=%s%s", u.botUsername, domain.ReferralStartPrefix, code)
}

// HandleReferralButton shows the user's deeplink plus, per AI model, the
// admin markup, the referrer's share of it and what has been earned so far.
func (u *BotUseCase) HandleReferralButton(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	if u.referrals == nil || u.botUsername == "" {
		return u.tg.SendMessage(chatID, i18n.T(lang, "referral.unavailable"))
	}
	stats, err := u.referrals.Stats(ctx, user.ID)
	if err != nil {
		return err
	}
	markups := map[string]float64{}
	if u.pricing != nil {
		if markups, err = u.pricing.Markups(ctx); err != nil {
			return err
		}
	}
	earned := make(map[string]float64, len(stats.ByModel))
	for _, e := range stats.ByModel {
		earned[e.Kind+":"+e.Provider] = e.EarnedUSD
	}

	link := u.referralLink(stats.Code)
	var b strings.Builder
	b.WriteString(i18n.T(lang, "referral.intro", formatPercent(domain.ReferralShare*100), formatCostUSD(domain.SignupBonusUSD), formatCostUSD(domain.ReferredBonusUSD)))
	b.WriteString("\n\n" + i18n.T(lang, "referral.link", link))
	b.WriteString("\n" + i18n.T(lang, "referral.stats", stats.ReferredCount, formatCostUSD(stats.TotalUSD)))
	b.WriteString("\n\n" + i18n.T(lang, "referral.models_header"))
	for _, m := range pricedModels {
		pct := markups[m.key()]
		b.WriteString("\n" + i18n.T(lang, "referral.model_line", m.Label, formatPercent(pct), formatPercent(pct*domain.ReferralShare), formatCostUSD(earned[m.key()])))
	}
	rows := [][]ports.InlineButton{{{
		Text: i18n.T(lang, "referral.share"),
		URL:  "https://t.me/share/url?url=" + url.QueryEscape(link),
	}}}
	if u.withdrawals != nil {
		bal, err := u.withdrawals.Balance(ctx, user.ID)
		if err != nil {
			return err
		}
		b.WriteString("\n\n" + i18n.T(lang, "referral.balance", formatMoney(bal.AvailableUSD())))
		rows = append(rows, []ports.InlineButton{{Text: i18n.T(lang, "referral.withdraw"), CallbackData: cbWithdraw + ":menu"}})
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, b.String(), rows)
}
