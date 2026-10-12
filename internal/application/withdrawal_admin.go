package application

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

const withdrawalPageSize = 8

var withdrawalStatuses = []string{
	domain.WithdrawalStatusPending, domain.WithdrawalStatusInfoRequested,
	domain.WithdrawalStatusCompleted, domain.WithdrawalStatusRejected, domain.WithdrawalStatusCancelled,
}

// handleWithdrawalAdminCallback handles "adm:wd:*" payloads:
// "list:<status>:<page>", "view:<id>", "info:<id>", "reject:<id>", "done:<id>".
func (u *BotUseCase) handleWithdrawalAdminCallback(ctx context.Context, chatID int64, st *adminState, arg string) error {
	if u.withdrawals == nil {
		return nil
	}
	parts := strings.Split(arg, ":")
	switch parts[0] {
	case "list":
		if len(parts) != 3 || !domain.ValidWithdrawalStatus(parts[1]) {
			return nil
		}
		page, _ := strconv.Atoi(parts[2])
		st.awaiting, st.targetID = "", 0
		u.setAdminSession(chatID, st)
		return u.sendWithdrawalList(ctx, chatID, st, parts[1], page)
	case "view", "info", "reject", "done":
		if len(parts) != 2 {
			return nil
		}
		id, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return nil
		}
		req, err := u.withdrawals.Get(ctx, id)
		if err != nil {
			return u.withdrawalAdminError(chatID, st, err)
		}
		switch parts[0] {
		case "view":
			return u.sendWithdrawalDetail(ctx, chatID, st, req)
		case "info":
			st.awaiting, st.targetID = "wdinfo", id
			u.setAdminSession(chatID, st)
			return u.tg.SendMessage(chatID, i18n.T(st.lang, "wd.admin_info_prompt", id))
		case "reject":
			st.awaiting, st.targetID = "wdreject", id
			u.setAdminSession(chatID, st)
			return u.tg.SendMessage(chatID, i18n.T(st.lang, "wd.admin_reject_prompt", id))
		default:
			return u.completeWithdrawal(ctx, chatID, st, req)
		}
	}
	return nil
}

func (u *BotUseCase) withdrawalAdminError(chatID int64, st *adminState, err error) error {
	if text, ok := withdrawErrText(st.lang, err); ok {
		return u.tg.SendMessage(chatID, text)
	}
	return err
}

func (u *BotUseCase) completeWithdrawal(ctx context.Context, chatID int64, st *adminState, req *domain.WithdrawalRequest) error {
	if err := u.withdrawals.Complete(ctx, req.ID); err != nil {
		return u.withdrawalAdminError(chatID, st, err)
	}
	lang := u.withdrawalUserLang(ctx, req)
	_ = u.tg.SendMessage(req.TelegramID, i18n.T(lang, "wd.user_completed", req.ID, formatMoney(req.AmountUSD)))
	req.Status = domain.WithdrawalStatusCompleted
	return u.sendWithdrawalDetail(ctx, chatID, st, req)
}

// finishWithdrawalAdminText handles the admin's typed question ("wdinfo") or
// rejection reason ("wdreject").
func (u *BotUseCase) finishWithdrawalAdminText(ctx context.Context, chatID int64, st *adminState, text string) error {
	if u.withdrawals == nil {
		return nil
	}
	id, kind := st.targetID, st.awaiting
	if utf8.RuneCountInString(text) > maxWithdrawMessage || (kind == "wdinfo" && text == "") {
		return u.tg.SendMessage(chatID, i18n.T(st.lang, "wd.err_message", maxWithdrawMessage))
	}
	req, err := u.withdrawals.Get(ctx, id)
	if err != nil {
		st.awaiting, st.targetID = "", 0
		return u.withdrawalAdminError(chatID, st, err)
	}
	if kind == "wdinfo" {
		err = u.withdrawals.RequestInfo(ctx, id, text)
	} else {
		err = u.withdrawals.Reject(ctx, id, text)
	}
	st.awaiting, st.targetID = "", 0
	if err != nil {
		return u.withdrawalAdminError(chatID, st, err)
	}
	lang := u.withdrawalUserLang(ctx, req)
	if kind == "wdinfo" {
		_ = u.tg.SendMessageWithInlineKeyboard(req.TelegramID, i18n.T(lang, "wd.user_info", req.ID, text),
			[][]ports.InlineButton{{{Text: i18n.T(lang, "wd.btn_reply"), CallbackData: fmt.Sprintf("%s:reply:%d", cbWithdraw, req.ID)}}})
		req.Status = domain.WithdrawalStatusInfoRequested
	} else {
		_ = u.tg.SendMessage(req.TelegramID, i18n.T(lang, "wd.user_rejected", req.ID, text))
		req.Status = domain.WithdrawalStatusRejected
	}
	return u.sendWithdrawalDetail(ctx, chatID, st, req)
}

func (u *BotUseCase) sendWithdrawalList(ctx context.Context, chatID int64, st *adminState, status string, page int) error {
	if page < 0 {
		page = 0
	}
	reqs, total64, err := u.withdrawals.List(ctx, status, withdrawalPageSize, page*withdrawalPageSize)
	if err != nil {
		return err
	}
	total := int(total64)
	var rows [][]ports.InlineButton
	for _, r := range reqs {
		rows = append(rows, []ports.InlineButton{{
			Text:         fmt.Sprintf("#%d %s · $%s · %s", r.ID, withdrawSender(r), formatMoney(r.AmountUSD), i18n.T(st.lang, "wd.method."+r.Method)),
			CallbackData: fmt.Sprintf("%s:wd:view:%d", cbAdmin, r.ID),
		}})
	}
	var nav []ports.InlineButton
	if page > 0 {
		nav = append(nav, ports.InlineButton{Text: "⬅️", CallbackData: fmt.Sprintf("%s:wd:list:%s:%d", cbAdmin, status, page-1)})
	}
	if (page+1)*withdrawalPageSize < total {
		nav = append(nav, ports.InlineButton{Text: "➡️", CallbackData: fmt.Sprintf("%s:wd:list:%s:%d", cbAdmin, status, page+1)})
	}
	if len(nav) > 0 {
		rows = append(rows, nav)
	}
	var filters []ports.InlineButton
	for _, s := range withdrawalStatuses {
		if s != status {
			filters = append(filters, ports.InlineButton{Text: i18n.T(st.lang, "wd.status."+s), CallbackData: fmt.Sprintf("%s:wd:list:%s:0", cbAdmin, s)})
		}
	}
	for len(filters) > 0 {
		n := min(2, len(filters))
		rows = append(rows, filters[:n])
		filters = filters[n:]
	}
	rows = append(rows, []ports.InlineButton{{Text: i18n.T(st.lang, "support.back"), CallbackData: cbAdmin + ":list:0"}})
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(st.lang, "wd.admin_list_header", i18n.T(st.lang, "wd.status."+status), total), rows)
}

func (u *BotUseCase) sendWithdrawalDetail(ctx context.Context, chatID int64, st *adminState, r *domain.WithdrawalRequest) error {
	text := i18n.T(st.lang, "wd.admin_detail", r.ID, withdrawSender(*r), r.TelegramID,
		i18n.T(st.lang, "wd.method."+r.Method), formatMoney(r.AmountUSD), i18n.T(st.lang, "wd.status."+r.Status),
		r.CreatedAt.UTC().Format("2006-01-02 15:04")) + withdrawalDetailsText(st.lang, r)
	msgs, err := u.withdrawals.Messages(ctx, r.ID)
	if err != nil {
		return err
	}
	text += withdrawalThread(st.lang, msgs)
	var rows [][]ports.InlineButton
	if r.IsOpen() {
		btn := func(label, action string) ports.InlineButton {
			return ports.InlineButton{Text: i18n.T(st.lang, label), CallbackData: fmt.Sprintf("%s:wd:%s:%d", cbAdmin, action, r.ID)}
		}
		rows = append(rows,
			[]ports.InlineButton{btn("wd.btn_complete", "done")},
			[]ports.InlineButton{btn("wd.btn_ask_info", "info"), btn("wd.btn_reject", "reject")})
	}
	rows = append(rows, []ports.InlineButton{{Text: i18n.T(st.lang, "support.back"), CallbackData: fmt.Sprintf("%s:wd:list:%s:0", cbAdmin, r.Status)}})
	return u.tg.SendMessageWithInlineKeyboard(chatID, text, rows)
}
