package application

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// clientWizardMode distinguishes whether a wizard in progress is creating a
// brand new client or editing an existing one.
type clientWizardMode int

const (
	wizardModeCreate clientWizardMode = iota
	wizardModeEdit
)

// clientWizardField enumerates the questions asked while creating or
// editing a client, in the order they are asked.
type clientWizardField int

const (
	fieldName clientWizardField = iota
	fieldMaterial
	fieldGoals
	fieldPlatform
	fieldLanguage
)

var wizardFieldOrder = []clientWizardField{fieldName, fieldMaterial, fieldGoals, fieldPlatform, fieldLanguage}

// clientWizardState tracks the in-progress "New Client" or "Edit Client"
// conversation for a single chat. State lives only in memory: it is a
// best-effort UX affordance, not durable data.
type clientWizardState struct {
	mode       clientWizardMode
	fieldIndex int
	draft      domain.Client
}

const (
	cbClientList          = "client_list"
	cbClientMenu          = "client_menu"
	cbClientGenerate      = "client_generate"
	cbClientProfile       = "client_profile"
	cbClientEdit          = "client_edit"
	cbClientRemove        = "client_remove"
	cbClientRemoveConfirm = "client_remove_confirm"
)

// HandleNewClientButton starts the "New Client" onboarding wizard, prompting
// for the first field (name).
func (u *BotUseCase) HandleNewClientButton(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}

	u.setWizard(chatID, &clientWizardState{
		mode:  wizardModeCreate,
		draft: domain.Client{UserID: user.ID, Status: domain.ClientStatusActive},
	})

	prompt := "Let's set up a new client 🚀 (send /cancel at any time to stop)\n\n" + fieldPrompt(fieldName)
	return u.tg.SendMessage(chatID, prompt)
}

// HandleMyClientsButton lists the requesting user's clients as an inline
// keyboard, one button per client.
func (u *BotUseCase) HandleMyClientsButton(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}

	return u.sendClientList(ctx, chatID, user.ID)
}

// HandleWizardText feeds free-text input into an in-progress client wizard,
// if one is active for the chat. It returns handled=false when there is no
// active wizard so callers can fall back to default message handling.
func (u *BotUseCase) HandleWizardText(ctx context.Context, chatID int64, text string) (handled bool, err error) {
	state, ok := u.getWizard(chatID)
	if !ok {
		return false, nil
	}

	trimmed := strings.TrimSpace(text)
	if strings.EqualFold(trimmed, "/cancel") {
		u.clearWizard(chatID)
		return true, u.tg.SendMessage(chatID, "Cancelled.")
	}

	field := wizardFieldOrder[state.fieldIndex]
	if state.mode != wizardModeEdit || trimmed != "-" {
		applyClientField(&state.draft, field, trimmed)
	}
	state.fieldIndex++

	if state.fieldIndex >= len(wizardFieldOrder) {
		u.clearWizard(chatID)
		return true, u.finishWizard(ctx, chatID, state)
	}

	nextField := wizardFieldOrder[state.fieldIndex]
	prompt := fieldPrompt(nextField)
	if state.mode == wizardModeEdit {
		prompt = fmt.Sprintf("%s\nCurrent value: %s\n(send - to keep it unchanged, or /cancel to stop editing)", prompt, currentFieldValue(state.draft, nextField))
	}
	return true, u.tg.SendMessage(chatID, prompt)
}

func (u *BotUseCase) finishWizard(ctx context.Context, chatID int64, state *clientWizardState) error {
	if state.mode == wizardModeCreate {
		if err := u.clients.Create(ctx, &state.draft); err != nil {
			return fmt.Errorf("create client: %w", err)
		}
		if err := u.tg.SendMessage(chatID, fmt.Sprintf("✅ Client '%s' created!", state.draft.Name)); err != nil {
			return err
		}
		return u.sendClientList(ctx, chatID, state.draft.UserID)
	}

	if err := u.clients.Update(ctx, &state.draft); err != nil {
		if errors.Is(err, domain.ErrClientNotFound) {
			return u.tg.SendMessage(chatID, "That client could not be found; it may have been removed.")
		}
		return fmt.Errorf("update client: %w", err)
	}
	if err := u.tg.SendMessage(chatID, "✅ Client updated."); err != nil {
		return err
	}
	return u.sendClientProfile(ctx, chatID, state.draft.ID)
}

// HandleCallbackQuery routes an inline keyboard button tap to the
// corresponding client menu/profile/edit/remove action.
func (u *BotUseCase) HandleCallbackQuery(ctx context.Context, cb CallbackQuery) error {
	ackErr := u.tg.AnswerCallbackQuery(cb.ID, "")

	action, idStr, hasID := strings.Cut(cb.Data, ":")

	var id int64
	if hasID {
		parsed, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			return errors.Join(ackErr, fmt.Errorf("parse client id from callback data %q: %w", cb.Data, err))
		}
		id = parsed
	}

	var err error
	switch action {
	case cbClientList:
		var user *domain.User
		user, _, err = u.getOrCreateUser(ctx, cb.TelegramUser)
		if err == nil {
			err = u.sendClientList(ctx, cb.ChatID, user.ID)
		}
	case cbClientMenu:
		err = u.sendClientMenu(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientGenerate:
		err = u.sendClientGeneratePlaceholder(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientProfile:
		err = u.sendClientProfile(ctx, cb.ChatID, id)
	case cbClientEdit:
		err = u.startEditWizard(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientRemove:
		err = u.sendClientRemoveConfirmation(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientRemoveConfirm:
		err = u.removeClient(ctx, cb.ChatID, cb.TelegramUser, id)
	default:
		err = fmt.Errorf("unknown callback action: %q", action)
	}

	return errors.Join(ackErr, err)
}

func (u *BotUseCase) sendClientList(ctx context.Context, chatID int64, userID int64) error {
	clients, err := u.clients.ListByUserID(ctx, userID)
	if err != nil {
		return fmt.Errorf("list clients: %w", err)
	}

	if len(clients) == 0 {
		return u.tg.SendMessage(chatID, "You don't have any clients yet. Tap \"New Client\" to add one.")
	}

	rows := make([][]ports.InlineButton, 0, len(clients))
	for _, c := range clients {
		rows = append(rows, []ports.InlineButton{
			{Text: c.Name, CallbackData: fmt.Sprintf("%s:%d", cbClientMenu, c.ID)},
		})
	}

	return u.tg.SendMessageWithInlineKeyboard(chatID, "Your clients:", rows)
}

// loadOwnedClient fetches a client and verifies it belongs to the requesting
// Telegram user, returning domain.ErrClientNotFound otherwise so it is
// indistinguishable from a missing client to the caller.
func (u *BotUseCase) loadOwnedClient(ctx context.Context, tgUser TelegramUser, clientID int64) (*domain.Client, error) {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return nil, fmt.Errorf("get or create user: %w", err)
	}

	client, err := u.clients.FindByID(ctx, clientID)
	if err != nil {
		return nil, err
	}

	if client.UserID != user.ID {
		return nil, domain.ErrClientNotFound
	}

	return client, nil
}

func (u *BotUseCase) sendClientMenu(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, err)
	}

	rows := [][]ports.InlineButton{
		{{Text: "🧠 Generate Content", CallbackData: fmt.Sprintf("%s:%d", cbClientGenerate, client.ID)}},
		{{Text: "👤 Profile", CallbackData: fmt.Sprintf("%s:%d", cbClientProfile, client.ID)}},
		{{Text: "⬅ Back to clients", CallbackData: cbClientList}},
	}

	return u.tg.SendMessageWithInlineKeyboard(chatID, fmt.Sprintf("Client: %s\nWhat would you like to do?", client.Name), rows)
}

// sendClientGeneratePlaceholder is a boilerplate stand-in for the future
// content generation flow described in the roadmap.
func (u *BotUseCase) sendClientGeneratePlaceholder(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, err)
	}

	return u.tg.SendMessage(chatID, fmt.Sprintf("🧠 Content generation for '%s' is coming soon!", client.Name))
}

func (u *BotUseCase) sendClientProfile(ctx context.Context, chatID int64, clientID int64) error {
	client, err := u.clients.FindByID(ctx, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, err)
	}

	text := formatClientProfile(*client)
	rows := [][]ports.InlineButton{
		{{Text: "✏️ Edit", CallbackData: fmt.Sprintf("%s:%d", cbClientEdit, client.ID)}},
		{{Text: "🗑 Remove client", CallbackData: fmt.Sprintf("%s:%d", cbClientRemove, client.ID)}},
		{{Text: "⬅ Back", CallbackData: fmt.Sprintf("%s:%d", cbClientMenu, client.ID)}},
	}

	return u.tg.SendMessageWithInlineKeyboard(chatID, text, rows)
}

func (u *BotUseCase) startEditWizard(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, err)
	}

	u.setWizard(chatID, &clientWizardState{
		mode:  wizardModeEdit,
		draft: *client,
	})

	firstField := wizardFieldOrder[0]
	prompt := fmt.Sprintf("Editing '%s'.\n\n%s\nCurrent value: %s\n(send - to keep it unchanged, or /cancel to stop editing)",
		client.Name, fieldPrompt(firstField), currentFieldValue(*client, firstField))
	return u.tg.SendMessage(chatID, prompt)
}

func (u *BotUseCase) sendClientRemoveConfirmation(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, err)
	}

	rows := [][]ports.InlineButton{
		{
			{Text: "✅ Yes, remove", CallbackData: fmt.Sprintf("%s:%d", cbClientRemoveConfirm, client.ID)},
			{Text: "❌ Cancel", CallbackData: fmt.Sprintf("%s:%d", cbClientProfile, client.ID)},
		},
	}

	text := fmt.Sprintf("⚠️ Are you sure you want to remove '%s'? This cannot be undone.", client.Name)
	return u.tg.SendMessageWithInlineKeyboard(chatID, text, rows)
}

func (u *BotUseCase) removeClient(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, err)
	}

	if err := u.clients.Delete(ctx, client.ID); err != nil {
		return fmt.Errorf("delete client: %w", err)
	}

	if err := u.tg.SendMessage(chatID, fmt.Sprintf("🗑 Client '%s' removed.", client.Name)); err != nil {
		return err
	}

	return u.sendClientList(ctx, chatID, client.UserID)
}

func (u *BotUseCase) replyClientNotFound(chatID int64, err error) error {
	if errors.Is(err, domain.ErrClientNotFound) {
		return u.tg.SendMessage(chatID, "That client could not be found.")
	}
	return fmt.Errorf("load client: %w", err)
}

func (u *BotUseCase) setWizard(chatID int64, state *clientWizardState) {
	u.wizardsMu.Lock()
	defer u.wizardsMu.Unlock()
	u.wizards[chatID] = state
}

func (u *BotUseCase) getWizard(chatID int64) (*clientWizardState, bool) {
	u.wizardsMu.Lock()
	defer u.wizardsMu.Unlock()
	state, ok := u.wizards[chatID]
	return state, ok
}

func (u *BotUseCase) clearWizard(chatID int64) {
	u.wizardsMu.Lock()
	defer u.wizardsMu.Unlock()
	delete(u.wizards, chatID)
}

func fieldPrompt(field clientWizardField) string {
	switch field {
	case fieldName:
		return "What's the client's name?"
	case fieldMaterial:
		return "What product, service or material does this client sell/promote?"
	case fieldGoals:
		return "What are the client's main goals? (e.g. grow audience, boost sales)"
	case fieldPlatform:
		return "Which platform is the primary focus? (e.g. instagram, tiktok, linkedin)"
	case fieldLanguage:
		return "What language should content be generated in? (e.g. en, es)"
	default:
		return ""
	}
}

func applyClientField(draft *domain.Client, field clientWizardField, value string) {
	switch field {
	case fieldName:
		draft.Name = value
	case fieldMaterial:
		draft.Material = value
	case fieldGoals:
		draft.Goals = value
	case fieldPlatform:
		draft.Platform = value
	case fieldLanguage:
		draft.Language = value
	}
}

func currentFieldValue(client domain.Client, field clientWizardField) string {
	switch field {
	case fieldName:
		return client.Name
	case fieldMaterial:
		return client.Material
	case fieldGoals:
		return client.Goals
	case fieldPlatform:
		return client.Platform
	case fieldLanguage:
		return client.Language
	default:
		return ""
	}
}

func formatClientProfile(c domain.Client) string {
	return fmt.Sprintf(
		"👤 %s\n\nMaterial: %s\nGoals: %s\nPlatform: %s\nLanguage: %s\nStatus: %s",
		c.Name, orDash(c.Material), orDash(c.Goals), orDash(c.Platform), orDash(c.Language), c.Status,
	)
}

func orDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}
