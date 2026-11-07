package application

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// pricedModel is one model whose markup the admin can configure.
type pricedModel struct {
	Kind     string
	Provider string
	Label    string
}

func (m pricedModel) key() string { return m.Kind + ":" + m.Provider }

// pricedModels lists the configurable models; the index is used in
// callback data.
var pricedModels = []pricedModel{
	{domain.UsageKindText, ports.LLMProviderXAI, "Grok (xAI) text"},
	{domain.UsageKindText, ports.LLMProviderGemini, "Gemini text"},
	{domain.UsageKindText, ports.LLMProviderOpenAI, "GPT-4o text"},
	{domain.UsageKindText, ports.LLMProviderAnthropic, "Claude text"},
	{domain.UsageKindImage, ports.ImageProviderDALLE, "DALL-E image"},
	{domain.UsageKindImage, ports.ImageProviderGemini, "Nano Banana 2 image"},
	{domain.UsageKindVideo, ports.VideoProviderWan25, "Wan 2.5 video"},
	{domain.UsageKindVideo, ports.VideoProviderXAI, "Grok (xAI) video"},
}

// SetPricingRepository enables the admin "Pricing" markup editor.
func (u *BotUseCase) SetPricingRepository(p ports.PricingRepository) {
	u.pricing = p
}

func validMarkup(p float64) bool {
	return !math.IsNaN(p) && !math.IsInf(p, 0) && p >= 0 && p <= domain.MaxMarkupPercent
}

func formatPercent(p float64) string {
	return strconv.FormatFloat(p, 'f', -1, 64)
}

func (u *BotUseCase) sendAdminPricing(ctx context.Context, chatID int64, st *adminState) error {
	markups, err := u.pricing.Markups(ctx)
	if err != nil {
		return err
	}
	rows := make([][]ports.InlineButton, 0, len(pricedModels)+1)
	for i, m := range pricedModels {
		rows = append(rows, []ports.InlineButton{{
			Text:         fmt.Sprintf("%s · +%s%%", m.Label, formatPercent(markups[m.key()])),
			CallbackData: fmt.Sprintf("%s:price:%d", cbAdmin, i),
		}})
	}
	rows = append(rows, []ports.InlineButton{{Text: i18n.T(st.lang, "admin.back_to_users"), CallbackData: cbAdmin + ":list:0"}})
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(st.lang, "admin.pricing_header"), rows)
}

func (u *BotUseCase) handleAdminPricingCallback(ctx context.Context, chatID int64, st *adminState, arg string) error {
	if u.pricing == nil {
		return nil
	}
	if arg == "" {
		st.awaiting, st.targetID = "", 0
		u.setAdminSession(chatID, st)
		return u.sendAdminPricing(ctx, chatID, st)
	}
	idx, err := strconv.Atoi(arg)
	if err != nil || idx < 0 || idx >= len(pricedModels) {
		return nil
	}
	markups, err := u.pricing.Markups(ctx)
	if err != nil {
		return err
	}
	m := pricedModels[idx]
	st.awaiting, st.targetID = "markup", int64(idx)
	u.setAdminSession(chatID, st)
	return u.tg.SendMessage(chatID, i18n.T(st.lang, "admin.pricing_prompt", m.Label, formatPercent(markups[m.key()]), formatPercent(domain.MaxMarkupPercent)))
}

func (u *BotUseCase) finishAdminMarkup(ctx context.Context, chatID int64, st *adminState, text string) error {
	percent, err := strconv.ParseFloat(strings.TrimSuffix(strings.ReplaceAll(text, ",", "."), "%"), 64)
	if err != nil || !validMarkup(percent) || st.targetID < 0 || int(st.targetID) >= len(pricedModels) {
		return u.tg.SendMessage(chatID, i18n.T(st.lang, "admin.pricing_invalid", formatPercent(domain.MaxMarkupPercent)))
	}
	m := pricedModels[st.targetID]
	if err := u.pricing.SetMarkup(ctx, m.Kind, m.Provider, percent); err != nil {
		return err
	}
	st.awaiting, st.targetID = "", 0
	if err := u.tg.SendMessage(chatID, i18n.T(st.lang, "admin.pricing_set", m.Label, formatPercent(percent))); err != nil {
		return err
	}
	return u.sendAdminPricing(ctx, chatID, st)
}
