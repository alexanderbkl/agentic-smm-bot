package application

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// cbWithdraw routes the user-facing withdrawal flow. Payloads: "menu",
// "m:<method>", "cur:<currency>", "chain:<index>", "all", "redeem",
// "redeemall", "list", "view:<id>", "cancel:<id>", "reply:<id>".
const cbWithdraw = "wd"

const (
	maxWithdrawMessage = 1000
	withdrawListSize   = 10

	wdStageField  = "field"
	wdStageAmount = "amount"
	wdStageRedeem = "redeem"
	wdStageReply  = "reply"
)

// withdrawState is the in-memory wizard state of one chat (lost on restart,
// like the other wizards).
type withdrawState struct {
	tgUser    TelegramUser
	userID    int64
	lang      i18n.Language
	stage     string
	method    string
	fields    []string
	idx       int
	details   map[string]string
	requestID int64
}

// SetWithdrawalRepository enables cash withdrawals and credit redemption of
// the referral balance, and the admin withdrawal queue.
func (u *BotUseCase) SetWithdrawalRepository(r ports.WithdrawalRepository) {
	u.withdrawals = r
}

func (u *BotUseCase) withdrawState(chatID int64) (*withdrawState, bool) {
	v, ok := u.withdrawStates.Load(chatID)
	if !ok {
		return nil, false
	}
	return v.(*withdrawState), true
}

func withdrawErrText(lang i18n.Language, err error) (string, bool) {
	switch {
	case errors.Is(err, domain.ErrWithdrawalBelowMinimum):
		return i18n.T(lang, "wd.err_min", formatMoney(domain.MinWithdrawalUSD)), true
	case errors.Is(err, domain.ErrInsufficientReferralBal):
		return i18n.T(lang, "wd.err_balance"), true
	case errors.Is(err, domain.ErrWithdrawalInvalidState), errors.Is(err, domain.ErrWithdrawalNotFound):
		return i18n.T(lang, "wd.err_state"), true
	}
	return "", false
}

func formatMoney(usd float64) string { return fmt.Sprintf("%.2f", usd) }

// parseMoney parses a user-typed amount ("12", "12.5", "12,50", "$12").
func parseMoney(s string) (float64, bool) {
	s = strings.ReplaceAll(strings.TrimPrefix(strings.TrimSpace(s), "$"), ",", ".")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v != v || v > 1e9 {
		return 0, false
	}
	return domain.RoundCents(v), true
}

func (u *BotUseCase) withdrawUser(ctx context.Context, tgUser TelegramUser) (*domain.User, i18n.Language, error) {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return nil, i18n.Default, fmt.Errorf("get or create user: %w", err)
	}
	return user, i18n.Normalize(user.PreferredLanguage), nil
}

// handleWithdrawCallback processes "wd:*" taps.
func (u *BotUseCase) handleWithdrawCallback(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	if u.withdrawals == nil {
		return nil
	}
	user, lang, err := u.withdrawUser(ctx, tgUser)
	if err != nil {
		return err
	}
	action, arg, _ := strings.Cut(payload, ":")
	switch action {
	case "menu":
		u.withdrawStates.Delete(chatID)
		return u.sendWithdrawMenu(ctx, chatID, user.ID, lang)
	case "m":
		if !domain.ValidWithdrawalMethod(arg) {
			return nil
		}
		return u.startWithdrawal(ctx, chatID, tgUser, user.ID, lang, arg)
	case "cur", "chain":
		st, ok := u.withdrawState(chatID)
		if !ok || st.stage != wdStageField || st.userID != user.ID {
			return nil
		}
		return u.acceptWithdrawField(ctx, chatID, st, u.resolveChoice(st, action, arg))
	case "all":
		st, ok := u.withdrawState(chatID)
		if !ok || st.stage != wdStageAmount || st.userID != user.ID {
			return nil
		}
		bal, err := u.withdrawals.Balance(ctx, user.ID)
		if err != nil {
			return err
		}
		return u.submitWithdrawal(ctx, chatID, st, bal.AvailableUSD())
	case "redeem":
		bal, err := u.withdrawals.Balance(ctx, user.ID)
		if err != nil {
			return err
		}
		if bal.AvailableUSD() < domain.MinWithdrawalUSD {
			return u.tg.SendMessage(chatID, i18n.T(lang, "wd.err_balance_min", formatMoney(domain.MinWithdrawalUSD), formatMoney(bal.AvailableUSD())))
		}
		u.withdrawStates.Store(chatID, &withdrawState{tgUser: tgUser, userID: user.ID, lang: lang, stage: wdStageRedeem})
		return u.tg.SendMessageWithInlineKeyboard(chatID,
			i18n.T(lang, "wd.redeem_prompt", formatMoney(domain.MinWithdrawalUSD), formatMoney(bal.AvailableUSD())),
			[][]ports.InlineButton{{{Text: i18n.T(lang, "wd.btn_all", formatMoney(bal.AvailableUSD())), CallbackData: cbWithdraw + ":redeemall"}}})
	case "redeemall":
		bal, err := u.withdrawals.Balance(ctx, user.ID)
		if err != nil {
			return err
		}
		return u.redeemCredits(ctx, chatID, user.ID, lang, bal.AvailableUSD())
	case "list":
		return u.sendMyWithdrawals(ctx, chatID, user.ID, lang)
	case "view", "cancel", "reply":
		id, convErr := strconv.ParseInt(arg, 10, 64)
		if convErr != nil {
			return nil
		}
		req, err := u.withdrawals.Get(ctx, id)
		if err != nil || req.UserID != user.ID {
			return u.tg.SendMessage(chatID, i18n.T(lang, "wd.err_state"))
		}
		switch action {
		case "view":
			return u.sendWithdrawalToUser(ctx, chatID, lang, req)
		case "cancel":
			if err := u.withdrawals.Cancel(ctx, id, user.ID); err != nil {
				if text, ok := withdrawErrText(lang, err); ok {
					return u.tg.SendMessage(chatID, text)
				}
				return err
			}
			return u.tg.SendMessage(chatID, i18n.T(lang, "wd.cancelled", id))
		default:
			if req.Status != domain.WithdrawalStatusInfoRequested {
				return u.tg.SendMessage(chatID, i18n.T(lang, "wd.err_state"))
			}
			u.withdrawStates.Store(chatID, &withdrawState{tgUser: tgUser, userID: user.ID, lang: lang, stage: wdStageReply, requestID: id})
			return u.tg.SendMessage(chatID, i18n.T(lang, "wd.reply_prompt", id))
		}
	}
	return nil
}

// resolveChoice turns a currency/chain button payload into the field value.
func (u *BotUseCase) resolveChoice(st *withdrawState, action, arg string) string {
	if action == "cur" {
		return arg
	}
	i, err := strconv.Atoi(arg)
	chains := domain.CryptoChains[st.details[domain.FieldCurrency]]
	if err != nil || i < 0 || i >= len(chains) {
		return ""
	}
	return chains[i]
}

// sendWithdrawMenu shows the balance and the available payout options.
func (u *BotUseCase) sendWithdrawMenu(ctx context.Context, chatID, userID int64, lang i18n.Language) error {
	bal, err := u.withdrawals.Balance(ctx, userID)
	if err != nil {
		return err
	}
	text := i18n.T(lang, "wd.menu", formatMoney(bal.BalanceUSD), formatMoney(bal.ReservedUSD), formatMoney(bal.AvailableUSD()), formatMoney(domain.MinWithdrawalUSD))
	var rows [][]ports.InlineButton
	if bal.AvailableUSD() >= domain.MinWithdrawalUSD {
		rows = append(rows, []ports.InlineButton{{Text: i18n.T(lang, "wd.btn_redeem"), CallbackData: cbWithdraw + ":redeem"}})
		for _, m := range domain.WithdrawalMethods {
			rows = append(rows, []ports.InlineButton{{Text: i18n.T(lang, "wd.method."+m), CallbackData: cbWithdraw + ":m:" + m}})
		}
	} else {
		text += "\n\n" + i18n.T(lang, "wd.too_low", formatMoney(domain.MinWithdrawalUSD))
	}
	rows = append(rows, []ports.InlineButton{{Text: i18n.T(lang, "wd.btn_my_requests"), CallbackData: cbWithdraw + ":list"}})
	return u.tg.SendMessageWithInlineKeyboard(chatID, text, rows)
}

func (u *BotUseCase) startWithdrawal(ctx context.Context, chatID int64, tgUser TelegramUser, userID int64, lang i18n.Language, method string) error {
	bal, err := u.withdrawals.Balance(ctx, userID)
	if err != nil {
		return err
	}
	if bal.AvailableUSD() < domain.MinWithdrawalUSD {
		return u.tg.SendMessage(chatID, i18n.T(lang, "wd.err_balance_min", formatMoney(domain.MinWithdrawalUSD), formatMoney(bal.AvailableUSD())))
	}
	st := &withdrawState{
		tgUser: tgUser, userID: userID, lang: lang, stage: wdStageField, method: method,
		fields: domain.WithdrawalFields(method), details: map[string]string{},
	}
	u.withdrawStates.Store(chatID, st)
	return u.promptWithdrawField(chatID, st)
}

func (u *BotUseCase) promptWithdrawField(chatID int64, st *withdrawState) error {
	key := st.fields[st.idx]
	prompt := i18n.T(st.lang, "wd.ask."+key)
	switch key {
	case domain.FieldCurrency:
		var row []ports.InlineButton
		for _, c := range domain.CryptoCurrencies {
			row = append(row, ports.InlineButton{Text: strings.ToUpper(c), CallbackData: cbWithdraw + ":cur:" + c})
		}
		return u.tg.SendMessageWithInlineKeyboard(chatID, prompt, [][]ports.InlineButton{row})
	case domain.FieldChain:
		var rows [][]ports.InlineButton
		for i, c := range domain.CryptoChains[st.details[domain.FieldCurrency]] {
			rows = append(rows, []ports.InlineButton{{Text: c, CallbackData: fmt.Sprintf("%s:chain:%d", cbWithdraw, i)}})
		}
		return u.tg.SendMessageWithInlineKeyboard(chatID, prompt, rows)
	}
	return u.tg.SendMessage(chatID, prompt+"\n"+i18n.T(st.lang, "wd.cancel_hint"))
}

// acceptWithdrawField validates the current field, then moves on to the next
// field or to the amount step.
func (u *BotUseCase) acceptWithdrawField(ctx context.Context, chatID int64, st *withdrawState, value string) error {
	key := st.fields[st.idx]
	var (
		clean string
		err   error
	)
	if key == domain.FieldChain {
		c, ok := domain.ValidCryptoChain(st.details[domain.FieldCurrency], value)
		if !ok {
			err = domain.ErrInvalidWithdrawalDetails
		}
		clean = c
	} else {
		clean, err = domain.ValidateWithdrawalField(key, value)
	}
	if err != nil {
		if sendErr := u.tg.SendMessage(chatID, i18n.T(st.lang, "wd.invalid."+key)); sendErr != nil {
			return sendErr
		}
		return u.promptWithdrawField(chatID, st)
	}
	st.details[key] = clean
	st.idx++
	if st.idx < len(st.fields) {
		return u.promptWithdrawField(chatID, st)
	}
	bal, err := u.withdrawals.Balance(ctx, st.userID)
	if err != nil {
		return err
	}
	st.stage = wdStageAmount
	return u.tg.SendMessageWithInlineKeyboard(chatID,
		i18n.T(st.lang, "wd.ask_amount", formatMoney(domain.MinWithdrawalUSD), formatMoney(bal.AvailableUSD())),
		[][]ports.InlineButton{{{Text: i18n.T(st.lang, "wd.btn_all", formatMoney(bal.AvailableUSD())), CallbackData: cbWithdraw + ":all"}}})
}

func (u *BotUseCase) submitWithdrawal(ctx context.Context, chatID int64, st *withdrawState, amount float64) error {
	req, err := u.withdrawals.Create(ctx, st.userID, st.method, amount, st.details)
	if err != nil {
		if text, ok := withdrawErrText(st.lang, err); ok {
			return u.tg.SendMessage(chatID, text)
		}
		return err
	}
	u.withdrawStates.Delete(chatID)
	if err := u.tg.SendMessage(chatID, i18n.T(st.lang, "wd.created", req.ID, formatMoney(req.AmountUSD))); err != nil {
		return err
	}
	u.notifyAdmins("wd.admin_new", req.ID, withdrawSender(*req), formatMoney(req.AmountUSD), i18n.T(i18n.Default, "wd.method."+req.Method))
	return nil
}

func (u *BotUseCase) redeemCredits(ctx context.Context, chatID, userID int64, lang i18n.Language, amount float64) error {
	if err := u.withdrawals.Redeem(ctx, userID, amount); err != nil {
		if text, ok := withdrawErrText(lang, err); ok {
			return u.tg.SendMessage(chatID, text)
		}
		return err
	}
	u.withdrawStates.Delete(chatID)
	return u.tg.SendMessage(chatID, i18n.T(lang, "wd.redeemed", formatMoney(amount)))
}

func (u *BotUseCase) notifyAdmins(key string, args ...interface{}) {
	for id := range u.adminIDs {
		_ = u.tg.SendMessage(id, i18n.T(i18n.Default, key, args...))
	}
}

func withdrawSender(r domain.WithdrawalRequest) string {
	return supportSender(domain.SupportRequest{Username: r.Username, FirstName: r.FirstName, TelegramID: r.TelegramID})
}

// handleWithdrawWizardText consumes the free-text steps of the withdrawal
// and redemption flows.
func (u *BotUseCase) handleWithdrawWizardText(ctx context.Context, chatID int64, text string) (bool, error) {
	if u.withdrawals == nil {
		return false, nil
	}
	st, ok := u.withdrawState(chatID)
	if !ok {
		return false, nil
	}
	trimmed := strings.TrimSpace(text)
	if strings.EqualFold(trimmed, "/cancel") {
		u.withdrawStates.Delete(chatID)
		return true, u.tg.SendMessage(chatID, i18n.T(st.lang, "wizard.cancelled"))
	}
	switch st.stage {
	case wdStageField:
		return true, u.acceptWithdrawField(ctx, chatID, st, trimmed)
	case wdStageAmount, wdStageRedeem:
		amount, ok := parseMoney(trimmed)
		if !ok {
			return true, u.tg.SendMessage(chatID, i18n.T(st.lang, "wd.err_amount"))
		}
		if st.stage == wdStageRedeem {
			return true, u.redeemCredits(ctx, chatID, st.userID, st.lang, amount)
		}
		return true, u.submitWithdrawal(ctx, chatID, st, amount)
	case wdStageReply:
		if trimmed == "" || utf8.RuneCountInString(trimmed) > maxWithdrawMessage {
			return true, u.tg.SendMessage(chatID, i18n.T(st.lang, "wd.err_message", maxWithdrawMessage))
		}
		if err := u.withdrawals.UserReply(ctx, st.requestID, st.userID, trimmed); err != nil {
			u.withdrawStates.Delete(chatID)
			if msg, ok := withdrawErrText(st.lang, err); ok {
				return true, u.tg.SendMessage(chatID, msg)
			}
			return true, err
		}
		u.withdrawStates.Delete(chatID)
		if err := u.tg.SendMessage(chatID, i18n.T(st.lang, "wd.reply_sent", st.requestID)); err != nil {
			return true, err
		}
		u.notifyAdmins("wd.admin_reply", st.requestID)
		return true, nil
	}
	return false, nil
}

// withdrawalDetailsText renders the payout details in field order.
func withdrawalDetailsText(lang i18n.Language, r *domain.WithdrawalRequest) string {
	var b strings.Builder
	for _, key := range domain.WithdrawalFields(r.Method) {
		v := r.Details[key]
		if key == domain.FieldCurrency {
			v = strings.ToUpper(v)
		}
		b.WriteString(fmt.Sprintf("\n• %s: %s", i18n.T(lang, "wd.field."+key), v))
	}
	return b.String()
}

func (u *BotUseCase) sendMyWithdrawals(ctx context.Context, chatID, userID int64, lang i18n.Language) error {
	reqs, err := u.withdrawals.ListByUser(ctx, userID, withdrawListSize)
	if err != nil {
		return err
	}
	if len(reqs) == 0 {
		return u.tg.SendMessage(chatID, i18n.T(lang, "wd.no_requests"))
	}
	rows := make([][]ports.InlineButton, 0, len(reqs))
	for _, r := range reqs {
		rows = append(rows, []ports.InlineButton{{
			Text:         fmt.Sprintf("#%d · $%s · %s", r.ID, formatMoney(r.AmountUSD), i18n.T(lang, "wd.status."+r.Status)),
			CallbackData: fmt.Sprintf("%s:view:%d", cbWithdraw, r.ID),
		}})
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "wd.my_requests"), rows)
}

func (u *BotUseCase) sendWithdrawalToUser(ctx context.Context, chatID int64, lang i18n.Language, r *domain.WithdrawalRequest) error {
	text := i18n.T(lang, "wd.user_detail", r.ID, i18n.T(lang, "wd.method."+r.Method), formatMoney(r.AmountUSD), i18n.T(lang, "wd.status."+r.Status)) + withdrawalDetailsText(lang, r)
	msgs, err := u.withdrawals.Messages(ctx, r.ID)
	if err != nil {
		return err
	}
	text += withdrawalThread(lang, msgs)
	var rows [][]ports.InlineButton
	if r.Status == domain.WithdrawalStatusInfoRequested {
		rows = append(rows, []ports.InlineButton{{Text: i18n.T(lang, "wd.btn_reply"), CallbackData: fmt.Sprintf("%s:reply:%d", cbWithdraw, r.ID)}})
	}
	if r.IsOpen() {
		rows = append(rows, []ports.InlineButton{{Text: i18n.T(lang, "wd.btn_cancel"), CallbackData: fmt.Sprintf("%s:cancel:%d", cbWithdraw, r.ID)}})
	}
	if len(rows) == 0 {
		return u.tg.SendMessage(chatID, text)
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, text, rows)
}

func withdrawalThread(lang i18n.Language, msgs []domain.WithdrawalMessage) string {
	if len(msgs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n" + i18n.T(lang, "wd.thread"))
	for _, m := range msgs {
		b.WriteString(fmt.Sprintf("\n[%s] %s", i18n.T(lang, "wd.author."+m.Author), m.Body))
	}
	return b.String()
}

// withdrawalUserLang resolves the requester's language for notifications.
func (u *BotUseCase) withdrawalUserLang(ctx context.Context, r *domain.WithdrawalRequest) i18n.Language {
	if user, err := u.users.FindByTelegramID(ctx, r.TelegramID); err == nil {
		return i18n.Normalize(user.PreferredLanguage)
	}
	return i18n.Default
}
