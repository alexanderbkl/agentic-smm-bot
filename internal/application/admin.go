package application

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// cbAdmin routes the admin interface. Payloads: "list:<page>", "search",
// "clear", "user:<id>".
const cbAdmin = "adm"

const adminPageSize = 8

// adminState is the per-chat admin session: the active search query and, when
// set, the user whose credit is being edited (awaiting an amount).
type adminState struct {
	actorUserID int64
	actorTGID   int64
	lang        i18n.Language
	query       string
	awaiting    string // "", "search", "credit" or "reply"
	targetID    int64  // user ID (credit) or support request ID (reply)
}

// SetAccounts enables credit enforcement (generations are refused unless the
// user's remaining credit covers the estimated cost), timezones and the
// admin interface. adminTelegramIDs are always admins; others need the
// "admin" role in the database.
func (u *BotUseCase) SetAccounts(accounts ports.AccountRepository, adminTelegramIDs []int64) {
	u.accounts = accounts
	u.adminIDs = toIDSet(adminTelegramIDs)
}

func (u *BotUseCase) adminSession(chatID int64) (*adminState, bool) {
	u.adminMu.Lock()
	defer u.adminMu.Unlock()
	st, ok := u.adminStates[chatID]
	return st, ok
}

func (u *BotUseCase) setAdminSession(chatID int64, st *adminState) {
	u.adminMu.Lock()
	defer u.adminMu.Unlock()
	u.adminStates[chatID] = st
}

func (u *BotUseCase) clearAdminSession(chatID int64) {
	u.adminMu.Lock()
	defer u.adminMu.Unlock()
	delete(u.adminStates, chatID)
}

// authorizeAdmin resolves the sender and verifies they are an admin. Non
// admins get no hint that the interface exists (ok=false, nil error).
func (u *BotUseCase) authorizeAdmin(ctx context.Context, tgUser TelegramUser) (user *domain.User, ok bool, err error) {
	if u.accounts == nil {
		return nil, false, nil
	}
	user, _, err = u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return nil, false, fmt.Errorf("get or create user: %w", err)
	}
	acct, err := u.accounts.Get(ctx, user.ID)
	if err != nil {
		return nil, false, err
	}
	return user, isAdmin(u.adminIDs, tgUser.TelegramID, acct.Role), nil
}

// HandleAdminCommand opens the admin menu (/admin).
func (u *BotUseCase) HandleAdminCommand(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, ok, err := u.authorizeAdmin(ctx, tgUser)
	if err != nil || !ok {
		return err
	}
	st := &adminState{actorUserID: user.ID, actorTGID: tgUser.TelegramID, lang: i18n.Normalize(user.PreferredLanguage)}
	u.setAdminSession(chatID, st)
	return u.sendAdminUsers(ctx, chatID, st, 0)
}

// handleAdminCallback processes "adm:*" taps.
func (u *BotUseCase) handleAdminCallback(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	user, ok, err := u.authorizeAdmin(ctx, tgUser)
	if err != nil || !ok {
		return err
	}
	st, exists := u.adminSession(chatID)
	if !exists || st.actorUserID != user.ID {
		st = &adminState{actorUserID: user.ID, actorTGID: tgUser.TelegramID, lang: i18n.Normalize(user.PreferredLanguage)}
	}
	action, arg, _ := strings.Cut(payload, ":")
	switch action {
	case "list":
		page, _ := strconv.Atoi(arg)
		st.awaiting, st.targetID = "", 0
		u.setAdminSession(chatID, st)
		return u.sendAdminUsers(ctx, chatID, st, page)
	case "search":
		st.awaiting, st.targetID = "search", 0
		u.setAdminSession(chatID, st)
		return u.tg.SendMessage(chatID, i18n.T(st.lang, "admin.search_prompt"))
	case "clear":
		st.query, st.awaiting, st.targetID = "", "", 0
		u.setAdminSession(chatID, st)
		return u.sendAdminUsers(ctx, chatID, st, 0)
	case "price":
		return u.handleAdminPricingCallback(ctx, chatID, st, arg)
	case "support":
		return u.handleSupportAdminCallback(ctx, chatID, st, arg)
	case "wd":
		return u.handleWithdrawalAdminCallback(ctx, chatID, st, arg)
	case "user":
		id, convErr := strconv.ParseInt(arg, 10, 64)
		if convErr != nil {
			return nil
		}
		st.awaiting, st.targetID = "", id
		u.setAdminSession(chatID, st)
		return u.sendAdminUserDetail(ctx, chatID, st, id)
	case "credit":
		id, convErr := strconv.ParseInt(arg, 10, 64)
		if convErr != nil {
			return nil
		}
		acct, err := u.accounts.Get(ctx, id)
		if err != nil {
			return err
		}
		st.awaiting, st.targetID = "credit", id
		u.setAdminSession(chatID, st)
		return u.tg.SendMessage(chatID, i18n.T(st.lang, "admin.credit_prompt", id, formatCostUSD(acct.CreditBalanceUSD)))
	case "role":
		return u.handleAdminRole(ctx, chatID, st, arg)
	}
	return nil
}

// sendAdminUserDetail shows one user with the actions available on them.
// Role changes live here rather than in the list so promoting someone is
// always a deliberate second tap.
func (u *BotUseCase) sendAdminUserDetail(ctx context.Context, chatID int64, st *adminState, targetID int64) error {
	acct, err := u.accounts.Get(ctx, targetID)
	if err != nil {
		return err
	}
	rows := [][]ports.InlineButton{
		{{Text: i18n.T(st.lang, "admin.set_credit"), CallbackData: fmt.Sprintf("%s:credit:%d", cbAdmin, targetID)}},
	}
	if acct.Role == domain.RoleAdmin {
		rows = append(rows, []ports.InlineButton{{
			Text:         i18n.T(st.lang, "admin.demote"),
			CallbackData: fmt.Sprintf("%s:role:%d:user", cbAdmin, targetID),
		}})
	} else {
		rows = append(rows, []ports.InlineButton{{
			Text:         i18n.T(st.lang, "admin.promote"),
			CallbackData: fmt.Sprintf("%s:role:%d:admin", cbAdmin, targetID),
		}})
	}
	rows = append(rows, []ports.InlineButton{{
		Text:         i18n.T(st.lang, "admin.back_to_users"),
		CallbackData: fmt.Sprintf("%s:list:0", cbAdmin),
	}})

	roleLabel := i18n.T(st.lang, "admin.role_user")
	if acct.Role == domain.RoleAdmin {
		roleLabel = i18n.T(st.lang, "admin.role_admin")
	}
	return u.tg.SendMessageWithInlineKeyboard(
		chatID,
		i18n.T(st.lang, "admin.user_detail", targetID, roleLabel, formatCostUSD(acct.CreditBalanceUSD)),
		rows,
	)
}

// handleAdminRole applies a promote/demote request. Payload is "<id>:<role>".
func (u *BotUseCase) handleAdminRole(ctx context.Context, chatID int64, st *adminState, arg string) error {
	idRaw, role, ok := strings.Cut(arg, ":")
	if !ok {
		return nil
	}
	targetID, convErr := strconv.ParseInt(idRaw, 10, 64)
	if convErr != nil {
		return nil
	}
	change, err := changeRole(ctx, u.accounts, st.actorUserID, targetID, role)
	if err != nil {
		switch {
		case errors.Is(err, ErrSelfDemotion):
			return u.tg.SendMessage(chatID, i18n.T(st.lang, "admin.role_self_demote"))
		case errors.Is(err, ErrLastAdmin):
			return u.tg.SendMessage(chatID, i18n.T(st.lang, "admin.role_last_admin"))
		default:
			return err
		}
	}
	if change.From != change.To {
		logRoleChange(change, st.actorTGID, 0)
		key := "admin.role_demoted"
		if change.To == domain.RoleAdmin {
			key = "admin.role_promoted"
		}
		if err := u.tg.SendMessage(chatID, i18n.T(st.lang, key, targetID)); err != nil {
			return err
		}
	}
	return u.sendAdminUserDetail(ctx, chatID, st, targetID)
}

// handleAdminWizardText consumes the free-text steps of the admin session
// (search query / credit amount).
func (u *BotUseCase) handleAdminWizardText(ctx context.Context, chatID int64, text string) (bool, error) {
	st, ok := u.adminSession(chatID)
	if !ok || st.awaiting == "" {
		return false, nil
	}
	trimmed := strings.TrimSpace(text)
	if strings.EqualFold(trimmed, "/cancel") {
		st.awaiting, st.targetID = "", 0
		return true, u.tg.SendMessage(chatID, i18n.T(st.lang, "wizard.cancelled"))
	}

	// Re-verify the actor is still an admin: roles can change mid-session.
	if u.accounts == nil {
		u.clearAdminSession(chatID)
		return false, nil
	}
	acct, err := u.accounts.Get(ctx, st.actorUserID)
	if err != nil {
		return true, err
	}
	if !isAdmin(u.adminIDs, st.actorTGID, acct.Role) {
		u.clearAdminSession(chatID)
		return false, nil
	}

	switch st.awaiting {
	case "markup":
		return true, u.finishAdminMarkup(ctx, chatID, st, trimmed)
	case "wdinfo", "wdreject":
		return true, u.finishWithdrawalAdminText(ctx, chatID, st, trimmed)
	case "reply":
		return true, u.sendSupportReply(ctx, chatID, st, trimmed)
	case "search":
		st.query, st.awaiting = trimmed, ""
		return true, u.sendAdminUsers(ctx, chatID, st, 0)
	case "credit":
		amount, parseErr := strconv.ParseFloat(strings.ReplaceAll(trimmed, ",", "."), 64)
		if parseErr != nil || !validCredit(amount) {
			return true, u.tg.SendMessage(chatID, i18n.T(st.lang, "admin.credit_invalid", formatCostUSD(maxCreditUSD)))
		}
		target := st.targetID
		if err := u.accounts.SetCreditBalance(ctx, target, amount); err != nil {
			return true, err
		}
		st.awaiting, st.targetID = "", 0
		if err := u.tg.SendMessage(chatID, i18n.T(st.lang, "admin.credit_set", target, formatCostUSD(amount))); err != nil {
			return true, err
		}
		return true, u.sendAdminUsers(ctx, chatID, st, 0)
	}
	return false, nil
}

// sendAdminUsers renders one page of users as selectable buttons with
// Prev/Next paging and search controls.
func (u *BotUseCase) sendAdminUsers(ctx context.Context, chatID int64, st *adminState, page int) error {
	if page < 0 {
		page = 0
	}
	users, total64, err := u.accounts.ListUsers(ctx, st.query, adminPageSize, page*adminPageSize)
	if err != nil {
		return err
	}
	total := int(total64)
	pages := (total + adminPageSize - 1) / adminPageSize
	if pages > 0 && page >= pages {
		page = pages - 1
		if users, _, err = u.accounts.ListUsers(ctx, st.query, adminPageSize, page*adminPageSize); err != nil {
			return err
		}
	}

	var rows [][]ports.InlineButton
	for _, row := range users {
		rows = append(rows, []ports.InlineButton{{
			Text:         adminUserLabel(row),
			CallbackData: fmt.Sprintf("%s:user:%d", cbAdmin, row.UserID),
		}})
	}
	var nav []ports.InlineButton
	if page > 0 {
		nav = append(nav, ports.InlineButton{Text: "⬅️", CallbackData: fmt.Sprintf("%s:list:%d", cbAdmin, page-1)})
	}
	if (page+1)*adminPageSize < total {
		nav = append(nav, ports.InlineButton{Text: "➡️", CallbackData: fmt.Sprintf("%s:list:%d", cbAdmin, page+1)})
	}
	if len(nav) > 0 {
		rows = append(rows, nav)
	}
	tools := []ports.InlineButton{{Text: i18n.T(st.lang, "admin.search"), CallbackData: cbAdmin + ":search"}}
	if st.query != "" {
		tools = append(tools, ports.InlineButton{Text: i18n.T(st.lang, "admin.clear_search"), CallbackData: cbAdmin + ":clear"})
	}
	rows = append(rows, tools)
	if u.pricing != nil {
		rows = append(rows, []ports.InlineButton{{Text: i18n.T(st.lang, "admin.pricing"), CallbackData: cbAdmin + ":price"}})
	}
	if u.support != nil {
		rows = append(rows, []ports.InlineButton{{Text: i18n.T(st.lang, "support.admin_inbox"), CallbackData: cbAdmin + ":support:list:open:0"}})
	}

	if u.withdrawals != nil {
		rows = append(rows, []ports.InlineButton{{Text: i18n.T(st.lang, "wd.admin_inbox"), CallbackData: cbAdmin + ":wd:list:pending:0"}})
	}

	curPage, maxPage := page+1, pages
	if maxPage == 0 {
		curPage, maxPage = 1, 1
	}
	header := i18n.T(st.lang, "admin.users_header", total, curPage, maxPage)
	if st.query != "" {
		header += "\n" + i18n.T(st.lang, "admin.filter", st.query)
	}
	if len(users) == 0 {
		header += "\n" + i18n.T(st.lang, "admin.no_users")
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, header, rows)
}

func adminUserLabel(r domain.AdminUserRow) string {
	name := r.FirstName
	if r.Username != "" {
		name = "@" + r.Username
	}
	if name == "" {
		name = strconv.FormatInt(r.TelegramID, 10)
	}
	return fmt.Sprintf("%s · $%s", name, formatCostUSD(r.CreditBalanceUSD))
}
