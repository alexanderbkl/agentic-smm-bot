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

const (
	supportContactEmail       = "asederado@gmail.com"
	supportContactTelegramURL = "https://t.me/codingtheworldonelineatatime"
	maxSupportMessage         = 2000
	supportPageSize           = 8
)

var supportStatuses = []string{
	domain.SupportStatusOpen, domain.SupportStatusAnswered,
	domain.SupportStatusResolved, domain.SupportStatusDiscarded,
}

// HandleSupportButton asks the user to describe their problem; the next text
// message is stored as a support request.
func (u *BotUseCase) HandleSupportButton(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	if u.support == nil {
		return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "support.email_only", supportContactEmail), supportChatKeyboard(lang))
	}
	u.supportAwaiting.Store(chatID, tgUser)
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "support.prompt", supportContactEmail), supportChatKeyboard(lang))
}

// supportChatKeyboard offers a direct chat with the owner on Telegram.
func supportChatKeyboard(lang i18n.Language) [][]ports.InlineButton {
	return [][]ports.InlineButton{{{Text: i18n.T(lang, "support.chat_direct"), URL: supportContactTelegramURL}}}
}

// handleSupportWizardText stores the petition typed after the Support button.
func (u *BotUseCase) handleSupportWizardText(ctx context.Context, chatID int64, text string) (bool, error) {
	v, ok := u.supportAwaiting.Load(chatID)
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
		u.supportAwaiting.Delete(chatID)
		return true, u.tg.SendMessage(chatID, i18n.T(lang, "wizard.cancelled"))
	}
	if trimmed == "" || utf8.RuneCountInString(trimmed) > maxSupportMessage {
		return true, u.tg.SendMessage(chatID, i18n.T(lang, "support.invalid", maxSupportMessage))
	}
	u.supportAwaiting.Delete(chatID)
	req, err := u.support.Create(ctx, user.ID, trimmed)
	if err != nil {
		return true, err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(lang, "support.received", req.ID, supportContactEmail)); err != nil {
		return true, err
	}
	for id := range u.adminIDs {
		_ = u.tg.SendMessage(id, i18n.T(i18n.Default, "support.admin_notify", req.ID, supportSender(*req)))
	}
	return true, nil
}

func supportSender(r domain.SupportRequest) string {
	if r.Username != "" {
		return "@" + r.Username
	}
	if r.FirstName != "" {
		return r.FirstName
	}
	return strconv.FormatInt(r.TelegramID, 10)
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// handleSupportAdminCallback handles "adm:support:*" payloads:
// "list:<status>:<page>", "view:<id>", "reply:<id>" and "set:<id>:<status>".
func (u *BotUseCase) handleSupportAdminCallback(ctx context.Context, chatID int64, st *adminState, arg string) error {
	if u.support == nil {
		return nil
	}
	parts := strings.Split(arg, ":")
	switch parts[0] {
	case "list":
		if len(parts) != 3 || !domain.ValidSupportStatus(parts[1]) {
			return nil
		}
		page, _ := strconv.Atoi(parts[2])
		st.awaiting, st.targetID = "", 0
		u.setAdminSession(chatID, st)
		return u.sendSupportList(ctx, chatID, st, parts[1], page)
	case "view", "reply", "set":
		if len(parts) < 2 {
			return nil
		}
		id, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return nil
		}
		req, err := u.support.Get(ctx, id)
		if err != nil {
			return err
		}
		switch parts[0] {
		case "view":
			return u.sendSupportDetail(chatID, st, req)
		case "reply":
			st.awaiting, st.targetID = "reply", id
			u.setAdminSession(chatID, st)
			return u.tg.SendMessage(chatID, i18n.T(st.lang, "support.reply_prompt", id))
		default:
			if len(parts) != 3 || !domain.ValidSupportStatus(parts[2]) {
				return nil
			}
			if err := u.support.SetStatus(ctx, id, parts[2], ""); err != nil {
				return err
			}
			req.Status = parts[2]
			return u.sendSupportDetail(chatID, st, req)
		}
	}
	return nil
}

func (u *BotUseCase) sendSupportList(ctx context.Context, chatID int64, st *adminState, status string, page int) error {
	if page < 0 {
		page = 0
	}
	reqs, total64, err := u.support.List(ctx, status, supportPageSize, page*supportPageSize)
	if err != nil {
		return err
	}
	total := int(total64)
	var rows [][]ports.InlineButton
	for _, r := range reqs {
		rows = append(rows, []ports.InlineButton{{
			Text:         fmt.Sprintf("#%d %s: %s", r.ID, supportSender(r), truncateRunes(r.Message, 30)),
			CallbackData: fmt.Sprintf("%s:support:view:%d", cbAdmin, r.ID),
		}})
	}
	var nav []ports.InlineButton
	if page > 0 {
		nav = append(nav, ports.InlineButton{Text: "⬅️", CallbackData: fmt.Sprintf("%s:support:list:%s:%d", cbAdmin, status, page-1)})
	}
	if (page+1)*supportPageSize < total {
		nav = append(nav, ports.InlineButton{Text: "➡️", CallbackData: fmt.Sprintf("%s:support:list:%s:%d", cbAdmin, status, page+1)})
	}
	if len(nav) > 0 {
		rows = append(rows, nav)
	}
	var filters []ports.InlineButton
	for _, s := range supportStatuses {
		if s != status {
			filters = append(filters, ports.InlineButton{Text: i18n.T(st.lang, "support.status."+s), CallbackData: fmt.Sprintf("%s:support:list:%s:0", cbAdmin, s)})
		}
	}
	rows = append(rows, filters, []ports.InlineButton{{Text: i18n.T(st.lang, "support.back"), CallbackData: cbAdmin + ":list:0"}})
	header := i18n.T(st.lang, "support.list_header", i18n.T(st.lang, "support.status."+status), total)
	return u.tg.SendMessageWithInlineKeyboard(chatID, header, rows)
}

func (u *BotUseCase) sendSupportDetail(chatID int64, st *adminState, r *domain.SupportRequest) error {
	text := i18n.T(st.lang, "support.detail", r.ID, supportSender(*r), r.TelegramID,
		i18n.T(st.lang, "support.status."+r.Status), r.CreatedAt.UTC().Format("2006-01-02 15:04"), r.Message)
	if r.AdminReply != "" {
		text += "\n\n" + i18n.T(st.lang, "support.detail_reply", r.AdminReply)
	}
	set := func(label, status string) ports.InlineButton {
		return ports.InlineButton{Text: i18n.T(st.lang, label), CallbackData: fmt.Sprintf("%s:support:set:%d:%s", cbAdmin, r.ID, status)}
	}
	rows := [][]ports.InlineButton{
		{{Text: i18n.T(st.lang, "support.btn_reply"), CallbackData: fmt.Sprintf("%s:support:reply:%d", cbAdmin, r.ID)}},
		{set("support.btn_resolve", domain.SupportStatusResolved), set("support.btn_discard", domain.SupportStatusDiscarded), set("support.btn_reopen", domain.SupportStatusOpen)},
		{{Text: i18n.T(st.lang, "support.back"), CallbackData: fmt.Sprintf("%s:support:list:%s:0", cbAdmin, r.Status)}},
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, text, rows)
}

// sendSupportReply delivers the admin's answer to the user and marks the
// request answered.
func (u *BotUseCase) sendSupportReply(ctx context.Context, chatID int64, st *adminState, reply string) error {
	if u.support == nil || reply == "" {
		return nil
	}
	req, err := u.support.Get(ctx, st.targetID)
	if err != nil {
		return err
	}
	userLang := i18n.Default
	if user, err := u.users.FindByTelegramID(ctx, req.TelegramID); err == nil {
		userLang = i18n.Normalize(user.PreferredLanguage)
	}
	if err := u.tg.SendMessage(req.TelegramID, i18n.T(userLang, "support.user_reply", req.ID, reply)); err != nil {
		return u.tg.SendMessage(chatID, i18n.T(st.lang, "support.reply_failed", err.Error()))
	}
	if err := u.support.SetStatus(ctx, req.ID, domain.SupportStatusAnswered, reply); err != nil {
		return err
	}
	st.awaiting, st.targetID = "", 0
	return u.tg.SendMessage(chatID, i18n.T(st.lang, "support.reply_sent", req.ID))
}
