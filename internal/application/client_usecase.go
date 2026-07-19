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
	// lang is the language the wizard's prompts/replies are rendered in,
	// captured from the user's preference when the wizard started.
	lang i18n.Language
}

type postWizardState struct {
	clientID   int64
	clientName string
	sysprompt  string
	lang       i18n.Language
}

type generatedPostIdeasState struct {
	clientID   int64
	sysprompt  string
	lang       i18n.Language
	topic      string
	variations [3]ports.PostVariation
}

const (
	cbClientList          = "client_list"
	cbClientMenu          = "client_menu"
	cbClientGenerate      = "client_generate"
	cbClientProfile       = "client_profile"
	cbClientEdit          = "client_edit"
	cbClientRemove        = "client_remove"
	cbClientRemoveConfirm = "client_remove_confirm"
	cbPostSave            = "post_save"
	cbPostRegen           = "post_regen"
	// cbSetLanguage is the callback action used by the /language picker;
	// unlike the other actions above its payload is a language code, not a
	// numeric client ID.
	cbSetLanguage = "set_language"
)

// HandleNewClientButton starts the "New Client" onboarding wizard, prompting
// for the first field (name).
func (u *BotUseCase) HandleNewClientButton(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}

	lang := i18n.Normalize(user.PreferredLanguage)
	u.setWizard(chatID, &clientWizardState{
		mode:  wizardModeCreate,
		draft: domain.Client{UserID: user.ID, Status: domain.ClientStatusActive},
		lang:  lang,
	})

	prompt := i18n.T(lang, "wizard.start_new_client") + "\n\n" + fieldPrompt(lang, fieldName)
	return u.tg.SendMessage(chatID, prompt)
}

// HandleMyClientsButton lists the requesting user's clients as an inline
// keyboard, one button per client.
func (u *BotUseCase) HandleMyClientsButton(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}

	return u.sendClientList(ctx, chatID, user.ID, i18n.Normalize(user.PreferredLanguage))
}

func (u *BotUseCase) HandleCreatePostCommand(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	return u.HandleMyClientsButton(ctx, chatID, tgUser)
}

// HandleWizardText feeds free-text input into an in-progress client wizard,
// if one is active for the chat. It returns handled=false when there is no
// active wizard so callers can fall back to default message handling.
func (u *BotUseCase) HandleWizardText(ctx context.Context, chatID int64, text string) (handled bool, err error) {
	state, ok := u.getWizard(chatID)
	if ok {
		trimmed := strings.TrimSpace(text)
		if strings.EqualFold(trimmed, "/cancel") {
			u.clearWizard(chatID)
			return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.cancelled"))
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
		prompt := fieldPrompt(state.lang, nextField)
		if state.mode == wizardModeEdit {
			prompt = fmt.Sprintf("%s\n%s\n%s", prompt,
				i18n.T(state.lang, "wizard.current_value", currentFieldValue(state.draft, nextField)),
				i18n.T(state.lang, "wizard.edit_hint"))
		}
		return true, u.tg.SendMessage(chatID, prompt)
	}

	postState, ok := u.getPostWizard(chatID)
	if !ok {
		return false, nil
	}
	return true, u.handlePostWizardText(ctx, chatID, strings.TrimSpace(text), postState)
}

func (u *BotUseCase) finishWizard(ctx context.Context, chatID int64, state *clientWizardState) error {
	if state.mode == wizardModeCreate {
		if err := u.clients.Create(ctx, &state.draft); err != nil {
			return fmt.Errorf("create client: %w", err)
		}
		if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "client.created", state.draft.Name)); err != nil {
			return err
		}
		return u.sendClientList(ctx, chatID, state.draft.UserID, state.lang)
	}

	if err := u.clients.Update(ctx, &state.draft); err != nil {
		if errors.Is(err, domain.ErrClientNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(state.lang, "client.not_found_removed"))
		}
		return fmt.Errorf("update client: %w", err)
	}
	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "client.updated")); err != nil {
		return err
	}
	return u.sendClientProfile(ctx, chatID, state.draft.ID, state.lang)
}

// HandleCallbackQuery routes an inline keyboard button tap to the
// corresponding client menu/profile/edit/remove action, or a language
// selection tap from the /language picker.
func (u *BotUseCase) HandleCallbackQuery(ctx context.Context, cb CallbackQuery) error {
	ackErr := u.tg.AnswerCallbackQuery(cb.ID, "")

	action, payload, hasPayload := strings.Cut(cb.Data, ":")

	if action == cbSetLanguage {
		if !hasPayload {
			return errors.Join(ackErr, fmt.Errorf("missing language code in callback data %q", cb.Data))
		}
		return errors.Join(ackErr, u.setLanguage(ctx, cb.ChatID, cb.TelegramUser, payload))
	}

	var err error
	switch action {
	case cbClientList:
		var user *domain.User
		user, _, err = u.getOrCreateUser(ctx, cb.TelegramUser)
		if err == nil {
			err = u.sendClientList(ctx, cb.ChatID, user.ID, i18n.Normalize(user.PreferredLanguage))
		}
	case cbClientMenu:
		id, parseErr := strconv.ParseInt(payload, 10, 64)
		if parseErr != nil {
			err = fmt.Errorf("parse client id from callback data %q: %w", cb.Data, parseErr)
			break
		}
		err = u.sendClientMenu(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientGenerate:
		id, parseErr := strconv.ParseInt(payload, 10, 64)
		if parseErr != nil {
			err = fmt.Errorf("parse client id from callback data %q: %w", cb.Data, parseErr)
			break
		}
		err = u.sendClientGenerate(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientProfile:
		id, parseErr := strconv.ParseInt(payload, 10, 64)
		if parseErr != nil {
			err = fmt.Errorf("parse client id from callback data %q: %w", cb.Data, parseErr)
			break
		}
		err = u.sendClientProfileFor(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientEdit:
		id, parseErr := strconv.ParseInt(payload, 10, 64)
		if parseErr != nil {
			err = fmt.Errorf("parse client id from callback data %q: %w", cb.Data, parseErr)
			break
		}
		err = u.startEditWizard(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientRemove:
		id, parseErr := strconv.ParseInt(payload, 10, 64)
		if parseErr != nil {
			err = fmt.Errorf("parse client id from callback data %q: %w", cb.Data, parseErr)
			break
		}
		err = u.sendClientRemoveConfirmation(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientRemoveConfirm:
		id, parseErr := strconv.ParseInt(payload, 10, 64)
		if parseErr != nil {
			err = fmt.Errorf("parse client id from callback data %q: %w", cb.Data, parseErr)
			break
		}
		err = u.removeClient(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbPostSave:
		err = u.savePostDraft(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbPostRegen:
		err = u.regeneratePostIdeas(ctx, cb.ChatID, payload)
	default:
		err = fmt.Errorf("unknown callback action: %q", action)
	}

	return errors.Join(ackErr, err)
}

func (u *BotUseCase) sendClientList(ctx context.Context, chatID int64, userID int64, lang i18n.Language) error {
	clients, err := u.clients.ListByUserID(ctx, userID)
	if err != nil {
		return fmt.Errorf("list clients: %w", err)
	}

	if len(clients) == 0 {
		return u.tg.SendMessage(chatID, i18n.T(lang, "client.none_yet"))
	}

	rows := make([][]ports.InlineButton, 0, len(clients))
	for _, c := range clients {
		rows = append(rows, []ports.InlineButton{
			{Text: c.Name, CallbackData: fmt.Sprintf("%s:%d", cbClientMenu, c.ID)},
		})
	}

	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "client.your_clients"), rows)
}

// loadOwnedClient fetches a client and verifies it belongs to the requesting
// Telegram user, returning domain.ErrClientNotFound otherwise so it is
// indistinguishable from a missing client to the caller. It also returns the
// requesting user's preferred language for rendering replies.
func (u *BotUseCase) loadOwnedClient(ctx context.Context, tgUser TelegramUser, clientID int64) (*domain.Client, i18n.Language, error) {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return nil, i18n.Default, fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	client, err := u.clients.FindByID(ctx, clientID)
	if err != nil {
		return nil, lang, err
	}

	if client.UserID != user.ID {
		return nil, lang, domain.ErrClientNotFound
	}

	return client, lang, nil
}

func (u *BotUseCase) sendClientMenu(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}

	rows := [][]ports.InlineButton{
		{{Text: i18n.T(lang, "button.generate_content"), CallbackData: fmt.Sprintf("%s:%d", cbClientGenerate, client.ID)}},
		{{Text: i18n.T(lang, "button.profile"), CallbackData: fmt.Sprintf("%s:%d", cbClientProfile, client.ID)}},
		{{Text: i18n.T(lang, "button.back_to_clients"), CallbackData: cbClientList}},
	}

	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "client.menu_prompt", client.Name), rows)
}

func (u *BotUseCase) sendClientGenerate(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}

	u.setPostWizard(chatID, &postWizardState{
		clientID:   client.ID,
		clientName: client.Name,
		sysprompt:  buildClientSystemPrompt(*client),
		lang:       lang,
	})
	return u.tg.SendMessage(chatID, i18n.T(lang, "create_post.ask_topic"))
}

// sendClientProfileFor loads the client (verifying ownership) before
// rendering its profile in the requesting user's language.
func (u *BotUseCase) sendClientProfileFor(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	_, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	return u.sendClientProfile(ctx, chatID, clientID, lang)
}

func (u *BotUseCase) sendClientProfile(ctx context.Context, chatID int64, clientID int64, lang i18n.Language) error {
	client, err := u.clients.FindByID(ctx, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}

	text := formatClientProfile(lang, *client)
	rows := [][]ports.InlineButton{
		{{Text: i18n.T(lang, "button.edit"), CallbackData: fmt.Sprintf("%s:%d", cbClientEdit, client.ID)}},
		{{Text: i18n.T(lang, "button.remove_client"), CallbackData: fmt.Sprintf("%s:%d", cbClientRemove, client.ID)}},
		{{Text: i18n.T(lang, "button.back"), CallbackData: fmt.Sprintf("%s:%d", cbClientMenu, client.ID)}},
	}

	return u.tg.SendMessageWithInlineKeyboard(chatID, text, rows)
}

func (u *BotUseCase) startEditWizard(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}

	u.setWizard(chatID, &clientWizardState{
		mode:  wizardModeEdit,
		draft: *client,
		lang:  lang,
	})

	firstField := wizardFieldOrder[0]
	prompt := fmt.Sprintf("%s\n\n%s\n%s\n%s",
		i18n.T(lang, "wizard.editing", client.Name),
		fieldPrompt(lang, firstField),
		i18n.T(lang, "wizard.current_value", currentFieldValue(*client, firstField)),
		i18n.T(lang, "wizard.edit_hint"))
	return u.tg.SendMessage(chatID, prompt)
}

func (u *BotUseCase) sendClientRemoveConfirmation(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}

	rows := [][]ports.InlineButton{
		{
			{Text: i18n.T(lang, "button.confirm_remove"), CallbackData: fmt.Sprintf("%s:%d", cbClientRemoveConfirm, client.ID)},
			{Text: i18n.T(lang, "button.cancel"), CallbackData: fmt.Sprintf("%s:%d", cbClientProfile, client.ID)},
		},
	}

	text := i18n.T(lang, "client.remove_confirm", client.Name)
	return u.tg.SendMessageWithInlineKeyboard(chatID, text, rows)
}

func (u *BotUseCase) removeClient(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}

	if err := u.clients.Delete(ctx, client.ID); err != nil {
		return fmt.Errorf("delete client: %w", err)
	}

	if err := u.tg.SendMessage(chatID, i18n.T(lang, "client.removed", client.Name)); err != nil {
		return err
	}

	return u.sendClientList(ctx, chatID, client.UserID, lang)
}

func (u *BotUseCase) replyClientNotFound(chatID int64, lang i18n.Language, err error) error {
	if errors.Is(err, domain.ErrClientNotFound) {
		return u.tg.SendMessage(chatID, i18n.T(lang, "client.not_found"))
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

func (u *BotUseCase) setPostWizard(chatID int64, state *postWizardState) {
	u.postWizardsMu.Lock()
	defer u.postWizardsMu.Unlock()
	u.postWizards[chatID] = state
}

func (u *BotUseCase) getPostWizard(chatID int64) (*postWizardState, bool) {
	u.postWizardsMu.Lock()
	defer u.postWizardsMu.Unlock()
	state, ok := u.postWizards[chatID]
	return state, ok
}

func (u *BotUseCase) clearPostWizard(chatID int64) {
	u.postWizardsMu.Lock()
	defer u.postWizardsMu.Unlock()
	delete(u.postWizards, chatID)
}

func (u *BotUseCase) setGeneratedPostIdeas(chatID int64, state *generatedPostIdeasState) {
	u.postIdeasMu.Lock()
	defer u.postIdeasMu.Unlock()
	u.postIdeas[chatID] = state
}

func (u *BotUseCase) getGeneratedPostIdeas(chatID int64) (*generatedPostIdeasState, bool) {
	u.postIdeasMu.Lock()
	defer u.postIdeasMu.Unlock()
	state, ok := u.postIdeas[chatID]
	return state, ok
}

func (u *BotUseCase) handlePostWizardText(ctx context.Context, chatID int64, topic string, state *postWizardState) error {
	u.clearPostWizard(chatID)
	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "create_post.generating")); err != nil {
		return err
	}

	if strings.EqualFold(topic, "/skip") {
		topic = ""
	}

	ideas, err := u.llm.GeneratePostIdeas(ctx, ports.PostIdeasRequest{
		ClientSystemPrompt: state.sysprompt,
		UserTopic:          topic,
		Lang:               string(state.lang),
	})
	if err != nil {
		return fmt.Errorf("generate post ideas: %w", err)
	}

	cache := &generatedPostIdeasState{
		clientID:   state.clientID,
		sysprompt:  state.sysprompt,
		lang:       state.lang,
		topic:      topic,
		variations: ideas.Variations,
	}
	u.setGeneratedPostIdeas(chatID, cache)

	return u.sendPostVariations(chatID, state.lang, state.clientID, ideas.Variations)
}

func (u *BotUseCase) sendPostVariations(chatID int64, lang i18n.Language, clientID int64, variations [3]ports.PostVariation) error {
	for i, variation := range variations {
		header := i18n.T(lang, "create_post.variation_header", i+1)
		text := fmt.Sprintf("%s\n\n%s\n\n🏷 %s\n\n🎨 Image prompt: %s",
			header,
			variation.Caption,
			strings.TrimSpace(strings.Join(variation.Hashtags, " ")),
			variation.ImagePrompt,
		)
		rows := [][]ports.InlineButton{
			{
				{
					Text:         i18n.T(lang, "button.save_draft"),
					CallbackData: fmt.Sprintf("%s:%d:%d", cbPostSave, i, clientID),
				},
				{
					Text:         i18n.T(lang, "button.regenerate"),
					CallbackData: fmt.Sprintf("%s:%d", cbPostRegen, clientID),
				},
			},
		}
		if err := u.tg.SendMessageWithInlineKeyboard(chatID, text, rows); err != nil {
			return err
		}
	}
	return nil
}

func (u *BotUseCase) savePostDraft(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	parts := strings.Split(payload, ":")
	if len(parts) != 2 {
		return fmt.Errorf("invalid post save payload: %q", payload)
	}
	variationIndex, err := strconv.Atoi(parts[0])
	if err != nil {
		return fmt.Errorf("parse variation index from %q: %w", payload, err)
	}
	clientID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return fmt.Errorf("parse client id from %q: %w", payload, err)
	}
	if variationIndex < 0 || variationIndex > 2 {
		return fmt.Errorf("invalid variation index: %d", variationIndex)
	}

	cache, ok := u.getGeneratedPostIdeas(chatID)
	if !ok || cache.clientID != clientID {
		return u.tg.SendMessage(chatID, i18n.T(lang, "create_post.session_expired"))
	}
	variation := cache.variations[variationIndex]
	draft := &domain.PostDraft{
		ClientID:    clientID,
		UserID:      user.ID,
		Variation:   variationIndex,
		Caption:     variation.Caption,
		Hashtags:    strings.Join(variation.Hashtags, " "),
		ImagePrompt: variation.ImagePrompt,
		Status:      "draft",
	}
	if err := u.postDrafts.Create(ctx, draft); err != nil {
		return fmt.Errorf("create draft: %w", err)
	}
	return u.tg.SendMessage(chatID, i18n.T(lang, "create_post.saved"))
}

func (u *BotUseCase) regeneratePostIdeas(ctx context.Context, chatID int64, payload string) error {
	clientID, err := strconv.ParseInt(payload, 10, 64)
	if err != nil {
		return fmt.Errorf("parse client id from %q: %w", payload, err)
	}

	cache, ok := u.getGeneratedPostIdeas(chatID)
	if !ok || cache.clientID != clientID {
		return u.tg.SendMessage(chatID, i18n.T(i18n.Default, "create_post.session_expired"))
	}

	if err := u.tg.SendMessage(chatID, i18n.T(cache.lang, "create_post.regenerating")); err != nil {
		return err
	}
	ideas, err := u.llm.GeneratePostIdeas(ctx, ports.PostIdeasRequest{
		ClientSystemPrompt: cache.sysprompt,
		UserTopic:          cache.topic,
		Lang:               string(cache.lang),
	})
	if err != nil {
		return fmt.Errorf("regenerate post ideas: %w", err)
	}

	cache.variations = ideas.Variations
	u.setGeneratedPostIdeas(chatID, cache)
	return u.sendPostVariations(chatID, cache.lang, clientID, ideas.Variations)
}

func fieldPrompt(lang i18n.Language, field clientWizardField) string {
	switch field {
	case fieldName:
		return i18n.T(lang, "wizard.prompt.name")
	case fieldMaterial:
		return i18n.T(lang, "wizard.prompt.material")
	case fieldGoals:
		return i18n.T(lang, "wizard.prompt.goals")
	case fieldPlatform:
		return i18n.T(lang, "wizard.prompt.platform")
	case fieldLanguage:
		return i18n.T(lang, "wizard.prompt.language")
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

func formatClientProfile(lang i18n.Language, c domain.Client) string {
	return i18n.T(lang, "client.profile",
		c.Name, orDash(c.Material), orDash(c.Goals), orDash(c.Platform), orDash(c.Language), c.Status)
}

func orDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}
