package application

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/imagestore"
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
	// quick marks the one-question first-run wizard: the user describes what
	// they post about and the remaining fields take sensible defaults, so a
	// brand costs one reply instead of five. 35 of 56 registered users never
	// sent the six messages the full wizard needs, and none of them created a
	// brand. The five-field form is still reachable through Edit client.
	quick bool
	// lang is the language the wizard's prompts/replies are rendered in,
	// captured from the user's preference when the wizard started.
	lang i18n.Language
}

type postWizardState struct {
	userID     int64
	clientID   int64
	clientName string
	sysprompt  string
	lang       i18n.Language
	// contentLang is the client's configured language, used for generated
	// post text (as opposed to lang, the user's bot UI language).
	contentLang string
	llm         string
}

type generatedPostIdeasState struct {
	userID    int64
	clientID  int64
	sysprompt string
	lang      i18n.Language
	// contentLang is the client's configured language for generated text.
	contentLang string
	topic       string
	variations  [3]ports.PostVariation
	llm         string
	costUSD     *float64
	// trendInput and newsjackPrompt are set when the ideas came from the
	// Newsjack flow, so "Regenerate" re-runs GenerateNewsjackIdeas.
	trendInput     string
	newsjackPrompt string
}

// instagramWizardField enumerates the questions asked while connecting a
// client's Instagram account, in the order they are asked.
type instagramWizardField int

const (
	fieldInstagramAccountID instagramWizardField = iota
	fieldInstagramAccessToken
)

var instagramWizardFieldOrder = []instagramWizardField{fieldInstagramAccountID, fieldInstagramAccessToken}

// instagramWizardState tracks the in-progress "Connect Instagram"
// conversation for a single chat. Like clientWizardState, it lives only in
// memory: it is a best-effort UX affordance, not durable data.
type instagramWizardState struct {
	clientID   int64
	fieldIndex int
	accountID  string
	lang       i18n.Language
}

// tiktokWizardField enumerates the questions asked while connecting a
// client's TikTok account, in the order they are asked, mirroring
// instagramWizardField.
type tiktokWizardField int

const (
	fieldTikTokOpenID tiktokWizardField = iota
	fieldTikTokAccessToken
)

var tiktokWizardFieldOrder = []tiktokWizardField{fieldTikTokOpenID, fieldTikTokAccessToken}

// tiktokWizardState tracks the in-progress "Connect TikTok" conversation
// for a single chat, mirroring instagramWizardState.
type tiktokWizardState struct {
	clientID   int64
	fieldIndex int
	openID     string
	lang       i18n.Language
}

// scheduleWizardState tracks the in-progress "Schedule Post" conversation
// for a single chat, which asks for a single free-text date/time answer.
// Like the other wizard states, it lives only in memory: it is a
// best-effort UX affordance, not durable data (the resulting scheduled job
// is what's actually durable, once enqueued).
type scheduleWizardState struct {
	postDraftID int64
	lang        i18n.Language
	// loc is the user's timezone; input is interpreted in it and stored as UTC.
	loc *time.Location
}

const (
	cbClientList = "client_list"
	// cbNewClient starts the client wizard from an inline button (first-run
	// onboarding), where there is no menu text to match.
	cbNewClient      = "client_new"
	cbClientMenu     = "client_menu"
	cbClientGenerate = "client_generate"
	// cbBatchConfirm runs the "generate N posts" offer made when a user types a
	// bare number outside the post wizard.
	cbBatchConfirm        = "batch_confirm"
	cbClientProfile       = "client_profile"
	cbClientEdit          = "client_edit"
	cbClientRemove        = "client_remove"
	cbClientRemoveConfirm = "client_remove_confirm"
	cbClientImages        = "client_images"
	cbClientPosts         = "client_posts"
	cbPostSave            = "post_save"
	cbPostUploadMedia     = "post_upload_media"
	cbPostRegen           = "post_regen"
	// cbPostModify starts the "✏️ Modify with instructions" wizard for a
	// single cached post variation, locking its variationIndex so a
	// free-text follow-up edits just that variation instead of
	// regenerating all 3 (unlike cbPostRegen).
	cbPostModify = "post_modify"
	cbPostRemove = "post_remove"
	// cbPostEdit opens the edit menu of a saved, unpublished draft
	// (payload "draftID" or "draftID:action", see post_edit_wizard.go).
	cbPostEdit          = "post_edit"
	cbPostRemoveConfirm = "post_remove_confirm"
	cbImgGenerate       = "img_gen"
	cbImgKeep           = "img_keep"
	cbImgDelete         = "img_delete"
	cbImgDiscard        = "img_discard"
	// cbDraftImage generates an image for an already-saved draft from its
	// stored image prompt (payload "draftID"), so the one-tap path from
	// "Draft saved" to "Publish" does not depend on the in-memory
	// variation cache that dies with the process.
	cbDraftImage = "draft_img"
	// cbVidGenerate triggers image-to-video generation (Wan 2.5 via
	// fal.ai) from a previously generated image, mirroring cbImgGenerate.
	cbVidGenerate = "vid_gen"
	// cbVidProvider is the video model choice (payload "imageID:provider")
	// shown after cbVidGenerate; cbVideoStandaloneProvider is the same for
	// the standalone video wizard (payload "clientID:provider").
	cbVidProvider             = "vid_prov"
	cbVideoStandaloneProvider = "client_video_standalone_prov"
	// cbPostLLM is the text LLM choice (payload "clientID:provider")
	// shown before the /create_post topic prompt.
	cbPostLLM = "post_llm"
	// cbVidGenCustom / cbVidGenAuto are the two choices offered after
	// cbVidGenerate: the user's own motion/negative prompts (wizard) or
	// LLM-generated ones.
	cbVidGenCustom = "vid_gen_custom"
	cbVidGenAuto   = "vid_gen_auto"
	cbVidKeep      = "vid_keep"
	// cbVidPromptKeep / cbVidPromptModify let the user accept or rewrite
	// (with a custom description) the LLM-generated motion or negative
	// prompt before the video is generated.
	cbVidMotionKeep   = "vid_motion_keep"
	cbVidMotionModify = "vid_motion_mod"
	cbVidNegKeep      = "vid_neg_keep"
	cbVidNegModify    = "vid_neg_mod"
	cbVidDelete       = "vid_delete"
	cbVidDiscard      = "vid_discard"
	// cbClientVideos lists every video generated for a client, mirroring
	// cbClientImages.
	cbClientVideos = "client_videos"
	// cbPostPublish triggers publishing a saved post draft (with its first
	// attached image) to Instagram via ports.SocialPublisher.
	cbPostPublish = "post_publish"
	// cbClientConnectInstagram starts the wizard that collects and persists
	// a client's Instagram Graph API credentials (account ID + access
	// token), which publishPostDraft later reads via
	// domain.Client.HasInstagramCredentials.
	cbClientConnectInstagram = "client_connect_instagram"
	// cbInstaAuthRequest files a support request so the owner can add the
	// account to the Meta app (which the user cannot do themselves).
	cbInstaAuthRequest = "insta_auth_request"
	// cbInstaToken continues to the manual token step, for the rare user who
	// already has a long-lived token.
	cbInstaToken = "insta_token"
	// cbClientConnectTikTok starts the wizard that collects and persists a
	// client's TikTok Content Posting API credentials (open_id + access
	// token), mirroring cbClientConnectInstagram.
	cbClientConnectTikTok = "client_connect_tiktok"
	// cbPostPublishTikTok triggers publishing a saved post draft to TikTok,
	// mirroring cbPostPublish (which targets Instagram).
	cbPostPublishTikTok = "post_publish_tiktok"
	// cbClientConnectLinkedIn sends the LinkedIn OAuth authorization link.
	cbClientConnectLinkedIn = "client_connect_linkedin"
	// cbPostPublishLinkedIn publishes a saved post draft to LinkedIn
	// (text-only posts are allowed).
	cbPostPublishLinkedIn = "post_publish_linkedin"
	// cbSetLanguage is the callback action used by the /language picker;
	// unlike the other actions above its payload is a language code, not a
	// numeric client ID.
	cbSetLanguage = "set_language"
	// cbPostSchedule starts the "Schedule Post" wizard (prompting for a
	// future date/time) for a saved post draft; finishScheduleWizard then
	// transactionally marks the draft scheduled and enqueues a
	// ports.JobEnqueuer background job to publish it at that time.
	cbPostSchedule = "post_schedule"
	// cbClientImageFromExamples and cbClientImageEdit start the two
	// photo-driven imageWizardState flows: composing a final image from up
	// to ports.MaxEditImages example photos, and editing a single photo
	// per a free-text prompt. Both call ports.ImageProvider.EditImage once
	// the user has supplied their photo(s) and prompt.
	cbClientImageFromExamples = "client_img_from_examples"
	cbClientImageEdit         = "client_img_edit"
	cbClientVideoStandalone   = "client_video_standalone"
	// cbClientImageGenerate starts the standalone "Generate Image" wizard:
	// a detached text-prompt-only ports.ImageProvider.GenerateImage call
	// not tied to any post draft/post idea variation (unlike cbImgGenerate,
	// which generates from a cached LLM variation's image prompt).
	cbClientImageGenerate = "client_img_gen_standalone"
	// cbClientImageProvider is the image model choice shown before those
	// three flows (payload "mode:clientID:provider").
	cbClientImageProvider = "client_img_prov"
)

// imageWizardMode distinguishes the two photo-driven image wizards: one
// composes a final image from multiple example photos, the other edits a
// single photo per a free-text instruction. Both share the same
// collect-photos-then-prompt flow and both call
// ports.ImageProvider.EditImage, only maxImages differs.
type imageWizardMode int

const (
	imageWizardModeFromExamples imageWizardMode = iota
	imageWizardModeEdit
)

// imageWizardStage tracks whether the wizard is still collecting photos or
// is now waiting for the free-text prompt that follows them.
type imageWizardStage int

const (
	imageWizardStageCollectingPhotos imageWizardStage = iota
	imageWizardStageAwaitingPrompt
)

// imageWizardState tracks an in-progress "Generate from examples"/"Edit
// image" conversation for a single chat. Like the other wizard states, it
// lives only in memory: it is a best-effort UX affordance, not durable
// data.
type imageWizardState struct {
	mode      imageWizardMode
	stage     imageWizardStage
	clientID  int64
	userID    int64
	lang      i18n.Language
	maxImages int
	images    []ports.ImageInput
	// providerName is the image model picked by the user ("" = default).
	providerName string
}

// sendFirstPostNudge turns a freshly created brand into one obvious next
// action: generate the first posts. The full client menu has 17 buttons, which
// is the wrong thing to show someone who has never seen the product work.
func (u *BotUseCase) sendFirstPostNudge(chatID int64, lang i18n.Language, clientID int64, clientName string) error {
	rows := [][]ports.InlineButton{
		{{Text: i18n.T(lang, "onboarding.first_posts"), CallbackData: fmt.Sprintf("%s:%d", cbClientGenerate, clientID)}},
		{{Text: i18n.T(lang, "onboarding.full_menu"), CallbackData: fmt.Sprintf("%s:%d", cbClientMenu, clientID)}},
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "onboarding.brand_ready", clientName), rows)
}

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
		draft: domain.Client{UserID: user.ID, Status: domain.ClientStatusActive, Language: string(lang)},
		lang:  lang,
		quick: true,
	})

	return u.tg.SendMessage(chatID, i18n.T(lang, "wizard.quick_prompt"))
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
	// "Create Post" is the first button a new user reaches for, and with no
	// brand it used to answer "you have no clients yet, press New Client" —
	// a menu button pointing at another menu button. Replayed in
	// funnel_replay_test.go as the exact dead end user 5880295525 hit. Start
	// the brand wizard directly instead.
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	clients, err := u.clients.ListByUserID(ctx, user.ID)
	if err == nil && len(clients) == 0 {
		return u.HandleNewClientButton(ctx, chatID, tgUser)
	}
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

		if state.quick {
			// One answer describes the brand; everything else is a default.
			u.clearWizard(chatID)
			value := trimmed
			if value == "" || strings.EqualFold(value, "/skip") {
				value = clientFieldDefault(fieldMaterial, state.lang)
			}
			applyClientField(&state.draft, fieldMaterial, value)
			return true, u.finishWizard(ctx, chatID, state)
		}

		field := wizardFieldOrder[state.fieldIndex]
		value := trimmed
		switch {
		case state.mode == wizardModeCreate && strings.EqualFold(trimmed, "/skip"):
			// Telegram users reflexively send /skip for optional wizard
			// steps. Treating it as the literal answer used to create
			// brands named "/skip" (or with language "/skip"), so apply a
			// sensible default instead.
			value = clientFieldDefault(field, state.lang)
		case state.mode == wizardModeEdit && (trimmed == "-" || strings.EqualFold(trimmed, "/skip")):
			// Keep the existing value (same as the documented "-").
			value = currentFieldValue(state.draft, field)
		}
		applyClientField(&state.draft, field, value)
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
		if handled, err := u.handleAdminWizardText(ctx, chatID, text); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handleBuyWizardText(ctx, chatID, text); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handleWithdrawWizardText(ctx, chatID, text); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handleSupportWizardText(ctx, chatID, text); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handleScheduleWizardText(ctx, chatID, text); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handleCreativeWizardText(ctx, chatID, text); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handlePlanText(ctx, chatID, text); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handleStandaloneVideoWizardText(ctx, chatID, text); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handleImageToVideoWizardText(ctx, chatID, text); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handlePostMediaUploadWizardText(ctx, chatID, text); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handleEditPostWizardText(ctx, chatID, text); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handleModifyPostVariationWizardText(ctx, chatID, text); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handleImageWizardText(ctx, chatID, text); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handleStandaloneImageWizardText(ctx, chatID, text); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handleTikTokWizardText(ctx, chatID, text); handled || err != nil {
			return handled, err
		}
		return u.handleInstagramWizardText(ctx, chatID, text)
	}
	return true, u.handlePostWizardText(ctx, chatID, strings.TrimSpace(text), postState)
}

// handleInstagramWizardText feeds free-text input into an in-progress
// "Connect Instagram" wizard, if one is active for the chat.
func (u *BotUseCase) handleInstagramWizardText(ctx context.Context, chatID int64, text string) (handled bool, err error) {
	state, ok := u.getInstagramWizard(chatID)
	if !ok {
		return false, nil
	}

	trimmed := strings.TrimSpace(text)
	if strings.EqualFold(trimmed, "/cancel") {
		u.clearInstagramWizard(chatID)
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.cancelled"))
	}

	switch instagramWizardFieldOrder[state.fieldIndex] {
	case fieldInstagramAccountID:
		state.accountID = trimmed
		// The token is generated by the app owner, not the user, so the
		// default path is a request to the owner. The token step stays
		// available for the rare account holder who already has one.
		rows := [][]ports.InlineButton{
			{{Text: i18n.T(state.lang, "button.instagram_request_auth"), CallbackData: cbInstaAuthRequest}},
			{{Text: i18n.T(state.lang, "button.instagram_have_token"), CallbackData: cbInstaToken}},
		}
		return true, u.tg.SendMessageWithInlineKeyboard(chatID,
			i18n.T(state.lang, "wizard.instagram.ask_next", state.accountID), rows)
	case fieldInstagramAccessToken:
		u.clearInstagramWizard(chatID)
		return true, u.finishInstagramWizard(ctx, chatID, state, trimmed)
	default:
		return true, fmt.Errorf("unknown instagram wizard field index: %d", state.fieldIndex)
	}
}

// startInstagramWizard begins the "Connect Instagram" conversation for a
// client, prompting for the first field (account ID).
func (u *BotUseCase) startInstagramWizard(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}

	u.setInstagramWizard(chatID, &instagramWizardState{clientID: client.ID, lang: lang})

	guide := i18n.T(lang, "wizard.instagram.start") + "\n\n" +
		i18n.T(lang, "wizard.instagram.guide", u.contactEmail, u.contactTelegram)
	if u.contactTelegram != "" {
		rows := [][]ports.InlineButton{{{
			Text: i18n.T(lang, "button.contact_developer"),
			URL:  "https://t.me/" + u.contactTelegram,
		}}}
		if err := u.tg.SendMessageWithInlineKeyboard(chatID, guide, rows); err != nil {
			return err
		}
	} else if err := u.tg.SendMessage(chatID, guide); err != nil {
		return err
	}
	return u.tg.SendMessage(chatID, i18n.T(lang, "wizard.instagram.prompt_account"))
}

// requestInstagramAuthorization turns "connect my Instagram" into a support
// request the owner can act on. Adding an account to the Meta app and minting
// its long-lived token is developer work: a user cannot do it, and asking them
// to try was a dead end. The request carries the client and account ID so the
// owner has everything needed to finish the connection by hand.
func (u *BotUseCase) requestInstagramAuthorization(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	state, ok := u.getInstagramWizard(chatID)
	if !ok {
		return u.tg.SendMessage(chatID, i18n.T(i18n.Default, "wizard.instagram.expired"))
	}
	lang := state.lang
	if u.support == nil {
		return u.tg.SendMessage(chatID, i18n.T(lang, "wizard.instagram.no_support"))
	}

	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}

	client, err := u.clients.FindByID(ctx, state.clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}

	body := fmt.Sprintf(
		"Instagram connection requested\nclient: %s (id %d, user %d)\ninstagram account id: %s\nrequested by: %s",
		client.Name, client.ID, user.ID, state.accountID, supportSender(domain.SupportRequest{Username: tgUser.Username, FirstName: tgUser.FirstName, TelegramID: tgUser.TelegramID}),
	)
	req, err := u.support.Create(ctx, user.ID, body)
	if err != nil {
		return fmt.Errorf("create support request: %w", err)
	}
	u.clearInstagramWizard(chatID)

	if err := u.tg.SendMessage(chatID, i18n.T(lang, "wizard.instagram.requested", req.ID)); err != nil {
		return err
	}
	for id := range u.adminIDs {
		_ = u.tg.SendMessage(id, i18n.T(i18n.Default, "support.admin_notify", req.ID, body))
	}
	return nil
}

// finishInstagramWizard persists the collected Instagram Graph API
// credentials for the client, letting publishPostDraft publish to it
// afterwards.
func (u *BotUseCase) finishInstagramWizard(ctx context.Context, chatID int64, state *instagramWizardState, accessToken string) error {
	if err := u.clients.UpdateInstagramCredentials(ctx, state.clientID, state.accountID, accessToken, nil); err != nil {
		if errors.Is(err, domain.ErrClientNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(state.lang, "client.not_found_removed"))
		}
		return fmt.Errorf("update client instagram credentials: %w", err)
	}

	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "client.instagram_connected")); err != nil {
		return err
	}
	return u.sendClientProfile(ctx, chatID, state.clientID, state.lang)
}

// handleTikTokWizardText feeds free-text input into an in-progress
// "Connect TikTok" wizard, if one is active for the chat, mirroring
// handleInstagramWizardText.
func (u *BotUseCase) handleTikTokWizardText(ctx context.Context, chatID int64, text string) (handled bool, err error) {
	state, ok := u.getTikTokWizard(chatID)
	if !ok {
		return false, nil
	}

	trimmed := strings.TrimSpace(text)
	if strings.EqualFold(trimmed, "/cancel") {
		u.clearTikTokWizard(chatID)
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.cancelled"))
	}

	switch tiktokWizardFieldOrder[state.fieldIndex] {
	case fieldTikTokOpenID:
		state.openID = trimmed
		state.fieldIndex++
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.tiktok.prompt_token"))
	case fieldTikTokAccessToken:
		u.clearTikTokWizard(chatID)
		return true, u.finishTikTokWizard(ctx, chatID, state, trimmed)
	default:
		return true, fmt.Errorf("unknown tiktok wizard field index: %d", state.fieldIndex)
	}
}

// startTikTokWizard begins the "Connect TikTok" conversation for a client,
// prompting for the first field (open_id), mirroring startInstagramWizard.
func (u *BotUseCase) startTikTokWizard(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}

	// The app is in review: TikTok rejects authorization for anyone not
	// added as a sandbox tester, so say so once instead of walking the user
	// through a flow that ends in an error page.
	if tiktokConnectPaused {
		return u.tg.SendMessage(chatID, i18n.T(lang, "client.tiktok_under_review"))
	}

	if u.tiktokLinker != nil && u.tiktokLinker.Enabled() {
		rows := [][]ports.InlineButton{{{
			Text: i18n.T(lang, "button.tiktok_authorize"),
			URL:  u.tiktokLinker.LinkFor(client.ID, chatID, string(lang)),
		}}}
		text := i18n.T(lang, "wizard.tiktok.start") + "\n\n" +
			i18n.T(lang, "wizard.tiktok.oauth_intro", u.contactEmail, u.contactTelegram)
		return u.tg.SendMessageWithInlineKeyboard(chatID, text, rows)
	}

	u.setTikTokWizard(chatID, &tiktokWizardState{clientID: client.ID, lang: lang})
	intro := i18n.T(lang, "wizard.tiktok.start") + "\n\n" +
		i18n.T(lang, "wizard.tiktok.manual_intro", u.contactEmail, u.contactTelegram)
	if err := u.tg.SendMessage(chatID, intro); err != nil {
		return err
	}
	return u.tg.SendMessage(chatID, i18n.T(lang, "wizard.tiktok.prompt_account"))
}

// startLinkedInWizard sends the LinkedIn OAuth authorization button, like
// startTikTokWizard does for TikTok. LinkedIn has no manual-credentials
// fallback, so an unconfigured server just says so.
func (u *BotUseCase) startLinkedInWizard(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}

	if u.linkedinLinker == nil || !u.linkedinLinker.Enabled() {
		return u.tg.SendMessage(chatID, i18n.T(lang, "wizard.linkedin.not_configured", u.contactEmail, u.contactTelegram))
	}

	rows := [][]ports.InlineButton{{{
		Text: i18n.T(lang, "button.linkedin_authorize"),
		URL:  u.linkedinLinker.LinkFor(client.ID, chatID, string(lang)),
	}}}
	text := i18n.T(lang, "wizard.linkedin.start") + "\n\n" +
		i18n.T(lang, "wizard.linkedin.oauth_intro", u.contactEmail, u.contactTelegram)
	return u.tg.SendMessageWithInlineKeyboard(chatID, text, rows)
}

// finishTikTokWizard persists the collected TikTok Content Posting API
// credentials for the client, letting publishPostDraft publish to it
// afterwards, mirroring finishInstagramWizard.
func (u *BotUseCase) finishTikTokWizard(ctx context.Context, chatID int64, state *tiktokWizardState, accessToken string) error {
	if err := u.clients.UpdateTikTokCredentials(ctx, state.clientID, state.openID, accessToken, nil); err != nil {
		if errors.Is(err, domain.ErrClientNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(state.lang, "client.not_found_removed"))
		}
		return fmt.Errorf("update client tiktok credentials: %w", err)
	}

	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "client.tiktok_connected")); err != nil {
		return err
	}
	return u.sendClientProfile(ctx, chatID, state.clientID, state.lang)
}

func (u *BotUseCase) finishWizard(ctx context.Context, chatID int64, state *clientWizardState) error {
	if state.mode == wizardModeCreate {
		if state.quick {
			applyQuickWizardDefaults(&state.draft, state.lang)
		}
		if err := u.clients.Create(ctx, &state.draft); err != nil {
			return fmt.Errorf("create client: %w", err)
		}
		if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "client.created", state.draft.Name)); err != nil {
			return err
		}
		// Generate the first post immediately instead of waiting for a tap:
		// every user who stopped right after creating a client stopped on this
		// nudge, never on an error. Fall back to the nudge if generation cannot
		// start (no credit, provider down) so the chat is never a dead end.
		if err := u.startFirstPostGeneration(ctx, chatID, &state.draft, state.lang); err != nil {
			if err := u.sendFirstPostNudge(chatID, state.lang, state.draft.ID, state.draft.Name); err != nil {
				return u.sendClientList(ctx, chatID, state.draft.UserID, state.lang)
			}
		}
		return nil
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
	action, payload, hasPayload := strings.Cut(cb.Data, ":")

	// Post removal answers the callback itself with a toast once done.
	var ackErr error
	if action != cbPostRemoveConfirm {
		ackErr = u.tg.AnswerCallbackQuery(cb.ID, "")
	}

	if action == cbSetLanguage {
		if !hasPayload {
			return errors.Join(ackErr, fmt.Errorf("missing language code in callback data %q", cb.Data))
		}
		return errors.Join(ackErr, u.setLanguage(ctx, cb.ChatID, cb.TelegramUser, payload))
	}

	var err error
	switch action {
	case cbNewClient:
		err = u.HandleNewClientButton(ctx, cb.ChatID, cb.TelegramUser)
	case cbClientList:
		var user *domain.User
		user, _, err = u.getOrCreateUser(ctx, cb.TelegramUser)
		if err == nil {
			err = u.sendClientList(ctx, cb.ChatID, user.ID, i18n.Normalize(user.PreferredLanguage))
		}
	case cbClientMenu:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.sendClientMenu(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientGenerate:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.sendClientGenerate(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbBatchConfirm:
		// payload is "<count>:<clientID>"
		countStr, clientStr, ok := strings.Cut(payload, ":")
		if !ok {
			err = fmt.Errorf("malformed batch confirm payload %q", cb.Data)
			break
		}
		count, countErr := strconv.Atoi(countStr)
		if countErr != nil || count < 2 || count > maxBatchPosts {
			err = fmt.Errorf("invalid batch count in %q", cb.Data)
			break
		}
		id, parseErr := parseClientIDFromPayload(clientStr, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.confirmBatchPosts(ctx, cb.ChatID, cb.TelegramUser, count, id)
	case cbClientProfile:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.sendClientProfileFor(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientEdit:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.startEditWizard(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientRemove:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.sendClientRemoveConfirmation(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientRemoveConfirm:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.removeClient(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientImages:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.sendClientImages(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientPosts:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.sendClientPosts(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbPostsPage:
		clientID, page, parseErr := parsePagePayload(payload)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.sendClientPostsPage(ctx, cb.ChatID, cb.TelegramUser, clientID, page)
	case cbPostOpen:
		id, parseErr := strconv.ParseInt(strings.TrimSpace(payload), 10, 64)
		if parseErr != nil {
			err = fmt.Errorf("parse post id from %q: %w", payload, parseErr)
			break
		}
		err = u.openPost(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbPostRemove:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.sendPostRemoveConfirmation(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbPostEdit:
		err = u.handlePostEditCallback(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbPostRemoveConfirm:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.removePostDraft(ctx, cb, id)
	case cbPostSave:
		err = u.savePostDraft(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbPostUploadMedia:
		err = u.startPostMediaUploadWizard(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbTimezone:
		err = u.setTimezone(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbPlan:
		err = u.handlePlanCallback(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbAdmin:
		err = u.handleAdminCallback(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbWithdraw:
		err = u.handleWithdrawCallback(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbBuy:
		err = u.handleBuyCallback(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbVideoStudio:
		err = u.handleVideoStudioCallback(ctx, cb, payload)
	case cbUsage:
		err = u.sendUsage(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbPostRegen:
		err = u.regeneratePostIdeas(ctx, cb.ChatID, payload)
	case cbPostModify:
		err = u.startModifyPostVariationWizard(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbImgGenerate:
		err = u.generateImage(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbDraftImage:
		err = u.generateDraftImage(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbImgKeep:
		err = u.keepImage(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbImgDelete, cbImgDiscard:
		err = u.removeImage(ctx, cb.ChatID, cb.TelegramUser, payload, action == cbImgDiscard)
	case cbVidGenerate:
		err = u.generateVideo(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbVidProvider:
		err = u.chooseVideoPromptMode(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbPostLLM:
		err = u.selectPostLLM(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbVideoStandaloneProvider:
		err = u.startStandaloneVideoWizardWithProvider(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbVidGenCustom:
		err = u.generateVideoCustom(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbVidGenAuto:
		err = u.generateVideoAuto(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbVidMotionKeep, cbVidMotionModify, cbVidNegKeep, cbVidNegModify:
		err = u.handleVideoPromptDecision(ctx, cb.ChatID, action)
	case cbVidKeep:
		err = u.keepVideo(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbVidDelete, cbVidDiscard:
		err = u.removeVideo(ctx, cb.ChatID, cb.TelegramUser, payload, action == cbVidDiscard)
	case cbClientVideos:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.sendClientVideos(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbPostPublish:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.publishPostDraft(ctx, cb.ChatID, cb.TelegramUser, id, ports.PublisherInstagram)
	case cbPostPublishTikTok:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.publishPostDraft(ctx, cb.ChatID, cb.TelegramUser, id, ports.PublisherTikTok)
	case cbPostPublishLinkedIn:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.publishPostDraft(ctx, cb.ChatID, cb.TelegramUser, id, ports.PublisherLinkedIn)
	case cbClientConnectLinkedIn:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.startLinkedInWizard(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbInstaAuthRequest:
		err = u.requestInstagramAuthorization(ctx, cb.ChatID, cb.TelegramUser)
	case cbInstaToken:
		state, ok := u.getInstagramWizard(cb.ChatID)
		if !ok {
			err = u.tg.SendMessage(cb.ChatID, i18n.T(i18n.Default, "wizard.instagram.expired"))
			break
		}
		state.fieldIndex++
		err = u.tg.SendMessage(cb.ChatID, i18n.T(state.lang, "wizard.instagram.prompt_token"))
	case cbClientConnectInstagram:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.startInstagramWizard(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientConnectTikTok:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.startTikTokWizard(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbPostSchedule:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.startScheduleWizard(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientImageFromExamples:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.askImageProvider(ctx, cb.ChatID, cb.TelegramUser, id, imageModeFromExamples)
	case cbClientImageEdit:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.askImageProvider(ctx, cb.ChatID, cb.TelegramUser, id, imageModeEdit)
	case cbClientVideoStandalone:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.askStandaloneVideoProvider(ctx, cb.ChatID, cb.TelegramUser, id)
	case cbClientImageGenerate:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		err = u.askImageProvider(ctx, cb.ChatID, cb.TelegramUser, id, imageModeGenerate)
	case cbBulkMedia:
		err = u.bulkChooseMedia(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbClientImageProvider:
		err = u.startImageFlowWithProvider(ctx, cb.ChatID, cb.TelegramUser, payload)
	case cbClientNewsjack, cbClientRoast, cbClientBulkMonth, cbBulkSkip:
		id, parseErr := parseClientIDFromPayload(payload, cb.Data)
		if parseErr != nil {
			err = parseErr
			break
		}
		switch action {
		case cbClientNewsjack:
			err = u.startNewsjack(ctx, cb.ChatID, cb.TelegramUser, id)
		case cbClientRoast:
			err = u.startRoast(ctx, cb.ChatID, cb.TelegramUser, id)
		case cbClientBulkMonth:
			err = u.startBulkMonthWizard(ctx, cb.ChatID, cb.TelegramUser, id)
		default:
			err = u.bulkSkip(ctx, cb.ChatID, id)
		}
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
		row := []ports.InlineButton{{
			Text:         i18n.T(lang, "onboarding.first_run_button"),
			CallbackData: cbNewClient,
		}}
		return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "client.none_yet"), [][]ports.InlineButton{row})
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

	rows := [][]ports.InlineButton{}
	// A brand with no publishing account gets that one step first: generating
	// content is worthless until there is somewhere to send it, and these
	// buttons used to sit at rows 14-16 of 17 where nobody found them.
	if !client.HasInstagramCredentials() && !client.HasTikTokCredentials() {
		rows = append(rows, []ports.InlineButton{
			{Text: i18n.T(lang, "button.connect_tiktok"), CallbackData: fmt.Sprintf("%s:%d", cbClientConnectTikTok, client.ID)},
			{Text: i18n.T(lang, "button.connect_instagram"), CallbackData: fmt.Sprintf("%s:%d", cbClientConnectInstagram, client.ID)},
		})
	}
	rows = append(rows, [][]ports.InlineButton{
		{{Text: i18n.T(lang, "button.generate_content"), CallbackData: fmt.Sprintf("%s:%d", cbClientGenerate, client.ID)}},
		{{Text: i18n.T(lang, "button.content_plan"), CallbackData: fmt.Sprintf("%s:start:%d", cbPlan, client.ID)}},
		{{Text: i18n.T(lang, "button.newsjack") + priceSuffix(estimateTextCostUSD("")), CallbackData: fmt.Sprintf("%s:%d", cbClientNewsjack, client.ID)}},
		{{Text: i18n.T(lang, "button.roast") + priceSuffix(estimateTextCostUSD("")), CallbackData: fmt.Sprintf("%s:%d", cbClientRoast, client.ID)}},
		{{Text: i18n.T(lang, "button.bulk_month") + priceSuffix(u.bulkEstimate(BulkMediaImage)), CallbackData: fmt.Sprintf("%s:%d", cbClientBulkMonth, client.ID)}},
		{{Text: i18n.T(lang, "button.profile"), CallbackData: fmt.Sprintf("%s:%d", cbClientProfile, client.ID)}},
		{{Text: i18n.T(lang, "button.view_posts"), CallbackData: fmt.Sprintf("%s:%d", cbClientPosts, client.ID)}},
		{{Text: i18n.T(lang, "button.view_images"), CallbackData: fmt.Sprintf("%s:%d", cbClientImages, client.ID)}},
		{{Text: i18n.T(lang, "button.view_videos"), CallbackData: fmt.Sprintf("%s:%d", cbClientVideos, client.ID)}},
		{{Text: i18n.T(lang, "button.image_from_examples") + priceSuffix(estimatedImageCostUSD), CallbackData: fmt.Sprintf("%s:%d", cbClientImageFromExamples, client.ID)}},
		{{Text: i18n.T(lang, "button.edit_image") + priceSuffix(estimatedImageCostUSD), CallbackData: fmt.Sprintf("%s:%d", cbClientImageEdit, client.ID)}},
		{{Text: i18n.T(lang, "button.generate_image_standalone") + priceSuffix(estimatedImageCostUSD), CallbackData: fmt.Sprintf("%s:%d", cbClientImageGenerate, client.ID)}},
		{{Text: i18n.T(lang, "button.generate_standalone_video") + priceSuffix(estimateVideoCostUSD(ports.VideoProviderWan25, 0)), CallbackData: fmt.Sprintf("%s:%d", cbClientVideoStandalone, client.ID)}},
		{{Text: i18n.T(lang, "button.connect_instagram"), CallbackData: fmt.Sprintf("%s:%d", cbClientConnectInstagram, client.ID)}},
		{{Text: i18n.T(lang, "button.connect_tiktok"), CallbackData: fmt.Sprintf("%s:%d", cbClientConnectTikTok, client.ID)}},
		{{Text: i18n.T(lang, "button.connect_linkedin"), CallbackData: fmt.Sprintf("%s:%d", cbClientConnectLinkedIn, client.ID)}},
		{{Text: i18n.T(lang, "button.back_to_clients"), CallbackData: cbClientList}},
	}...)

	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "client.menu_prompt", client.Name), rows)
}

func (u *BotUseCase) sendClientGenerate(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}

	// First post: do not make a brand-new user choose a model and type a
	// topic before they have seen the product work. One tap produces three
	// variations with the AI picking the angle; later posts keep the full
	// provider/topic flow.
	drafts, err := u.postDrafts.ListByClientID(ctx, client.ID)
	if err == nil && len(drafts) == 0 {
		return u.startFirstPostGeneration(ctx, chatID, client, lang)
	}

	if len(u.llmProviders) > 1 {
		return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "create_post.choose_llm"), u.llmChoiceRows(lang, client.ID))
	}

	return u.startPostWizard(chatID, client, lang, "")
}

// llmChoiceRows builds one button per registered text model, sorted by name,
// each with its pre-run estimate. New providers appear here automatically
// once they are registered (see SetLLMProviders).
func (u *BotUseCase) llmChoiceRows(lang i18n.Language, clientID int64) [][]ports.InlineButton {
	names := make([]string, 0, len(u.llmProviders))
	for name := range u.llmProviders {
		names = append(names, name)
	}
	sort.Strings(names)
	rows := make([][]ports.InlineButton, 0, len(names))
	for _, name := range names {
		rows = append(rows, []ports.InlineButton{{
			Text:         llmButtonLabel(lang, name) + priceSuffix(estimateTextCostUSD(name)),
			CallbackData: fmt.Sprintf("%s:%d:%s", cbPostLLM, clientID, name),
		}})
	}
	return rows
}

// llmButtonLabel prefers the localized label and falls back to the provider
// name so an unlabeled provider never renders as a raw translation key.
func llmButtonLabel(lang i18n.Language, name string) string {
	key := "button.llm_" + name
	label := i18n.T(lang, key)
	if label == key {
		return strings.ToUpper(name)
	}
	return label
}

// startFirstPostGeneration runs one generation immediately with the default
// model and an AI-chosen topic. It is the shortest honest path from "brand
// created" to "I can see what this product does".
func (u *BotUseCase) startFirstPostGeneration(ctx context.Context, chatID int64, client *domain.Client, lang i18n.Language) error {
	if err := u.tg.SendMessage(chatID, i18n.T(lang, "create_post.first_generation")); err != nil {
		return err
	}
	state := &postWizardState{
		userID:      client.UserID,
		clientID:    client.ID,
		clientName:  client.Name,
		sysprompt:   buildClientSystemPrompt(*client),
		lang:        lang,
		contentLang: client.Language,
	}
	u.setPostWizard(chatID, state)
	if err := u.handlePostWizardText(ctx, chatID, "", state); err != nil {
		return err
	}
	// A failed generation leaves no ideas cache and only a "try again" text:
	// give the user the button that starts it over.
	if _, ok := u.getGeneratedPostIdeas(chatID); !ok {
		return u.sendFirstPostNudge(chatID, lang, client.ID, client.Name)
	}
	// Persist the first variation instead of leaving three options and a row
	// of buttons. Ten of the eleven users who ever saw generated variations
	// saved none of them, so they ended the session with nothing they owned —
	// no draft, nothing to publish, nothing to come back to. A draft costs
	// nothing and is deletable, so the first post is saved automatically.
	// createPostDraftFromCache is idempotent: tapping Save on variation 1
	// later reuses this row rather than duplicating it.
	if _, err := u.createPostDraftFromCache(ctx, chatID, client.UserID, client.ID, 0); err != nil {
		log.Printf("first post: auto-save draft for client %d: %v", client.ID, err)
		return nil
	}
	return u.sendFirstPostSaved(ctx, chatID, lang, *client)
}

// sendFirstPostSaved closes the onboarding loop with the one step that decides
// whether the product can ever deliver: connecting an account to publish to.
// It was row 14 of the 17-button brand menu, which is why 0 of 56 registered
// users ever reached the publishing screen. Every comparable product
// (Buffer, Publer, Metricool, Postiz) asks for the account first.
//
// TikTok is offered as one tap because it is real OAuth. Instagram is not
// offered here on purpose: its connect flow asks for a Graph API business
// account ID and a hand-generated long-lived token, which is developer work,
// not onboarding.
func (u *BotUseCase) sendFirstPostSaved(ctx context.Context, chatID int64, lang i18n.Language, client domain.Client) error {
	rows := make([][]ports.InlineButton, 0, 3)
	if !client.HasTikTokCredentials() && !tiktokConnectPaused {
		rows = append(rows, []ports.InlineButton{{
			Text:         i18n.T(lang, "onboarding.connect_tiktok"),
			CallbackData: fmt.Sprintf("%s:%d", cbClientConnectTikTok, client.ID),
		}})
	}
	rows = append(rows,
		[]ports.InlineButton{{
			Text:         i18n.T(lang, "button.view_posts"),
			CallbackData: fmt.Sprintf("%s:%d", cbClientPosts, client.ID),
		}},
		[]ports.InlineButton{{
			Text:         i18n.T(lang, "onboarding.full_menu"),
			CallbackData: fmt.Sprintf("%s:%d", cbClientMenu, client.ID),
		}},
	)
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "create_post.first_saved"), rows)
}

func (u *BotUseCase) startPostWizard(chatID int64, client *domain.Client, lang i18n.Language, llmName string) error {
	u.setPostWizard(chatID, &postWizardState{
		userID:      client.UserID,
		clientID:    client.ID,
		clientName:  client.Name,
		sysprompt:   buildClientSystemPrompt(*client),
		lang:        lang,
		contentLang: client.Language,
		llm:         llmName,
	})
	return u.tg.SendMessage(chatID, i18n.T(lang, "create_post.ask_topic"))
}

// selectPostLLM handles cbPostLLM taps: it records the chosen text LLM and
// then asks for the post topic.
func (u *BotUseCase) selectPostLLM(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	parts := strings.SplitN(payload, ":", 2)
	if len(parts) != 2 {
		return fmt.Errorf("invalid post llm payload: %q", payload)
	}
	clientID, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return fmt.Errorf("parse client id from %q: %w", payload, err)
	}
	if _, ok := u.llmProviders[parts[1]]; !ok {
		return fmt.Errorf("unknown llm provider %q", parts[1])
	}
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	return u.startPostWizard(chatID, client, lang, parts[1])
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

	if err := u.removeClientAssets(ctx, client.ID); err != nil {
		return fmt.Errorf("remove client assets: %w", err)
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

func (u *BotUseCase) setInstagramWizard(chatID int64, state *instagramWizardState) {
	u.instagramWizardsMu.Lock()
	defer u.instagramWizardsMu.Unlock()
	u.instagramWizards[chatID] = state
}

func (u *BotUseCase) getInstagramWizard(chatID int64) (*instagramWizardState, bool) {
	u.instagramWizardsMu.Lock()
	defer u.instagramWizardsMu.Unlock()
	state, ok := u.instagramWizards[chatID]
	return state, ok
}

func (u *BotUseCase) clearInstagramWizard(chatID int64) {
	u.instagramWizardsMu.Lock()
	defer u.instagramWizardsMu.Unlock()
	delete(u.instagramWizards, chatID)
}

func (u *BotUseCase) setTikTokWizard(chatID int64, state *tiktokWizardState) {
	u.tiktokWizardsMu.Lock()
	defer u.tiktokWizardsMu.Unlock()
	u.tiktokWizards[chatID] = state
}

func (u *BotUseCase) getTikTokWizard(chatID int64) (*tiktokWizardState, bool) {
	u.tiktokWizardsMu.Lock()
	defer u.tiktokWizardsMu.Unlock()
	state, ok := u.tiktokWizards[chatID]
	return state, ok
}

func (u *BotUseCase) clearTikTokWizard(chatID int64) {
	u.tiktokWizardsMu.Lock()
	defer u.tiktokWizardsMu.Unlock()
	delete(u.tiktokWizards, chatID)
}

func (u *BotUseCase) setScheduleWizard(chatID int64, state *scheduleWizardState) {
	u.scheduleWizardsMu.Lock()
	defer u.scheduleWizardsMu.Unlock()
	u.scheduleWizards[chatID] = state
}

func (u *BotUseCase) getScheduleWizard(chatID int64) (*scheduleWizardState, bool) {
	u.scheduleWizardsMu.Lock()
	defer u.scheduleWizardsMu.Unlock()
	state, ok := u.scheduleWizards[chatID]
	return state, ok
}

func (u *BotUseCase) clearScheduleWizard(chatID int64) {
	u.scheduleWizardsMu.Lock()
	defer u.scheduleWizardsMu.Unlock()
	delete(u.scheduleWizards, chatID)
}

func (u *BotUseCase) setImageWizard(chatID int64, state *imageWizardState) {
	u.imageWizardsMu.Lock()
	defer u.imageWizardsMu.Unlock()
	u.imageWizards[chatID] = state
}

func (u *BotUseCase) getImageWizard(chatID int64) (*imageWizardState, bool) {
	u.imageWizardsMu.Lock()
	defer u.imageWizardsMu.Unlock()
	state, ok := u.imageWizards[chatID]
	return state, ok
}

func (u *BotUseCase) clearImageWizard(chatID int64) {
	u.imageWizardsMu.Lock()
	defer u.imageWizardsMu.Unlock()
	delete(u.imageWizards, chatID)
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
	if ok, err := u.ensureCredit(ctx, chatID, state.lang, state.userID, estimateTextCostUSD(state.llm)); err != nil || !ok {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "create_post.generating")+"\n"+estCostLine(state.lang, estimateTextCostUSD(state.llm))); err != nil {
		return err
	}

	if strings.EqualFold(topic, "/skip") {
		topic = ""
	}

	// A bare number is a request for that many posts, not a topic: users were
	// answering the "what topic?" prompt with "10" / "25" and getting three
	// variations about the number, then leaving. See batch_posts.go.
	if count, ok := parseBatchPostCount(topic); ok {
		return u.startBatchPosts(ctx, chatID, state, count)
	}

	ideas, err := u.llmByName(state.llm).GeneratePostIdeas(ctx, ports.PostIdeasRequest{
		ClientSystemPrompt: state.sysprompt,
		UserTopic:          topic,
		Lang:               state.contentLang,
		ImagePromptLang:    string(state.lang),
	})
	if err != nil {
		return u.replyPostIdeasFailure(chatID, state.lang, "generate post ideas", err)
	}

	u.recordTextUsage(ctx, state.userID, state.llm, ideas.CostUSD)
	cache := &generatedPostIdeasState{
		userID:      state.userID,
		clientID:    state.clientID,
		sysprompt:   state.sysprompt,
		lang:        state.lang,
		contentLang: state.contentLang,
		topic:       topic,
		variations:  ideas.Variations,
		llm:         state.llm,
		costUSD:     ideas.CostUSD,
	}
	u.setGeneratedPostIdeas(chatID, cache)

	return u.sendPostVariations(chatID, state.lang, state.clientID, ideas.Variations, ideas.CostUSD)
}

// replyPostIdeasFailure logs the LLM provider error and tells the user what
// went wrong instead of leaving them on the "generating" message. The wizard
// state is already cleared (or the cached ideas are untouched on regenerate),
// so the user can simply start over.
func (u *BotUseCase) replyPostIdeasFailure(chatID int64, lang i18n.Language, op string, cause error) error {
	log.Printf("%s failed for chat %d: %v", op, chatID, cause)
	msg := i18n.T(lang, "create_post.generation_failed", llmErrorSummary(lang, cause))
	if err := u.tg.SendMessage(chatID, msg); err != nil {
		return errors.Join(fmt.Errorf("%s: %w", op, cause), err)
	}
	return nil
}

// llmErrorSummary turns an LLM provider error into a short, user-friendly
// string: billing/quota problems (HTTP 429, billing_not_active, ...) get a
// dedicated explanation, anything else a truncated error snippet.
func llmErrorSummary(lang i18n.Language, err error) string {
	msg := err.Error()
	lower := strings.ToLower(msg)
	if strings.Contains(lower, "status 429") || strings.Contains(lower, "billing") ||
		strings.Contains(lower, "insufficient_quota") || strings.Contains(lower, "quota") {
		return i18n.T(lang, "create_post.generation_billing")
	}
	const maxLen = 200
	if r := []rune(msg); len(r) > maxLen {
		msg = string(r[:maxLen]) + "…"
	}
	return msg
}

func (u *BotUseCase) sendPostVariations(chatID int64, lang i18n.Language, clientID int64, variations [3]ports.PostVariation, cost *float64) error {
	for i, variation := range variations {
		header := i18n.T(lang, "create_post.variation_header", i+1)
		text := fmt.Sprintf("%s\n\n%s\n\n🏷 %s\n\n🎨 Image prompt: %s",
			header,
			formatVariationCaptions(variation),
			strings.TrimSpace(strings.Join(variation.Hashtags, " ")),
			variation.ImagePrompt,
		)
		if i == 0 {
			text = withActualCost(lang, text, cost)
		}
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
		providers := u.availableImageProviders()
		for _, provider := range providers {
			rows = append(rows, []ports.InlineButton{
				{
					Text:         i18n.T(lang, "button.generate_image") + " (" + u.providerDisplayName(provider.Name()) + ")" + priceSuffix(estimateImageCostUSD(provider.Name())),
					CallbackData: fmt.Sprintf("%s:%d:%d:%s", cbImgGenerate, i, clientID, provider.Name()),
				},
			})
		}
		rows = append(rows, []ports.InlineButton{
			{
				Text:         i18n.T(lang, "button.upload_media"),
				CallbackData: fmt.Sprintf("%s:%d:%d", cbPostUploadMedia, i, clientID),
			},
		})
		rows = append(rows, []ports.InlineButton{
			{
				Text:         i18n.T(lang, "button.modify_variation"),
				CallbackData: fmt.Sprintf("%s:%d:%d", cbPostModify, i, clientID),
			},
		})
		if err := u.tg.SendMessageWithInlineKeyboard(chatID, text, rows); err != nil {
			return err
		}
	}
	return nil
}

// errSessionExpired is returned internally when the in-memory generated
// post ideas cache for a chat/client no longer matches, so callers can
// render the localized "session expired" message.
var errSessionExpired = errors.New("post ideas session expired")

// imageVariationIndexStandalone marks a domain.GeneratedImage produced by
// the "generate from examples"/"edit image" wizards rather than one of the
// 3 LLM post-idea variations: it was never given a variationIndex into a
// generatedPostIdeasState cache, so keepImage must create its post draft
// directly from the image's own prompt instead of via
// createPostDraftFromCache.
const imageVariationIndexStandalone = -1

// createPostDraftFromCache persists a new post_drafts row from the cached
// LLM variation at variationIndex for clientID/chatID, returning
// errSessionExpired if the wizard's in-memory cache is missing or stale.
func (u *BotUseCase) createPostDraftFromCache(ctx context.Context, chatID int64, userID int64, clientID int64, variationIndex int) (*domain.PostDraft, error) {
	cache, ok := u.getGeneratedPostIdeas(chatID)
	if !ok || cache.clientID != clientID {
		// The cache can expire, or the bot can restart, between generating
		// media and saving the variation. An existing draft for that variation
		// is still the right answer, so reuse it before reporting a dead
		// session.
		if existing := u.findReusableDraft(ctx, userID, clientID, variationIndex); existing != nil {
			u.attachCachedMedia(ctx, existing)
			return existing, nil
		}
		return nil, errSessionExpired
	}

	// Saving the same variation twice must not create a second draft: the
	// first save already owns this variation's media, and a duplicate is how
	// users ended up with an empty draft next to the one holding their video.
	if existing := u.findReusableDraft(ctx, userID, clientID, variationIndex); existing != nil {
		u.attachCachedMedia(ctx, existing)
		return existing, nil
	}

	variation := cache.variations[variationIndex]
	draft := draftFromVariation(userID, clientID, variation, variationIndex, cache.costUSD, cache.llm)
	if err := u.postDrafts.Create(ctx, draft); err != nil {
		return nil, fmt.Errorf("create draft: %w", err)
	}
	// The image and/or video may already exist: generated for this variation
	// but never kept. Linking them here is what makes Publish work instead of
	// answering "add an image or video".
	u.attachCachedMedia(ctx, draft)
	return draft, nil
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

	draft, err := u.createPostDraftFromCache(ctx, chatID, user.ID, clientID, variationIndex)
	if err != nil {
		if errors.Is(err, errSessionExpired) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "create_post.session_expired"))
		}
		return err
	}
	// "Add an image to publish it" is wrong when the variation already has one:
	// pick the message that matches the draft's actual state.
	savedKey := "create_post.saved_next"
	if u.draftHasMedia(ctx, draft.ID) {
		savedKey = "create_post.saved"
	}
	if err := u.tg.SendMessage(chatID, i18n.T(lang, savedKey)); err != nil {
		return err
	}
	// Show the saved draft with its next actions immediately. Previously
	// this replied only "Draft saved!" and left the user with no way
	// forward, which is where every announcement-cohort user stopped.
	client, err := u.clients.FindByID(ctx, draft.ClientID)
	if err != nil {
		return nil
	}
	return u.sendPostDraftWithMedia(ctx, chatID, lang, *draft, client.HasLinkedInCredentials())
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

	if ok, err := u.ensureCredit(ctx, chatID, cache.lang, cache.userID, estimateTextCostUSD(cache.llm)); err != nil || !ok {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(cache.lang, "create_post.regenerating")+"\n"+estCostLine(cache.lang, estimateTextCostUSD(cache.llm))); err != nil {
		return err
	}
	var ideas *ports.PostIdeasResponse
	if cache.trendInput != "" {
		ideas, err = u.llmByName(cache.llm).GenerateNewsjackIdeas(ctx, cache.newsjackPrompt, cache.trendInput, cache.contentLang)
	} else {
		ideas, err = u.llmByName(cache.llm).GeneratePostIdeas(ctx, ports.PostIdeasRequest{
			ClientSystemPrompt: cache.sysprompt,
			UserTopic:          cache.topic,
			Lang:               cache.contentLang,
			ImagePromptLang:    string(cache.lang),
		})
	}
	if err != nil {
		return u.replyPostIdeasFailure(chatID, cache.lang, "regenerate post ideas", err)
	}

	u.recordTextUsage(ctx, cache.userID, cache.llm, ideas.CostUSD)
	cache.variations = ideas.Variations
	cache.costUSD = ideas.CostUSD
	u.setGeneratedPostIdeas(chatID, cache)
	return u.sendPostVariations(chatID, cache.lang, clientID, ideas.Variations, cache.costUSD)
}

// generateImage handles cbImgGenerate taps: it calls the chosen
// ports.ImageProvider (DALL-E) with the tapped variation's
// image prompt, persists the result to disk (under IMAGES_STORAGE_DIR) and
// the database, and replies with the photo plus Keep/Discard buttons.
func (u *BotUseCase) generateImage(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	parts := strings.SplitN(payload, ":", 3)
	if len(parts) != 3 {
		return fmt.Errorf("invalid image generate payload: %q", payload)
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
	providerName := parts[2]

	provider, ok := u.imageProviders[providerName]
	if !ok {
		return fmt.Errorf("unknown image provider: %q", providerName)
	}

	cache, ok := u.getGeneratedPostIdeas(chatID)
	if !ok || cache.clientID != clientID {
		return u.tg.SendMessage(chatID, i18n.T(lang, "create_post.session_expired"))
	}
	prompt := cache.variations[variationIndex].ImagePrompt

	if ok, err := u.ensureCredit(ctx, chatID, lang, user.ID, estimateImageCostUSD(provider.Name())); err != nil || !ok {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(lang, "image.generating", u.providerDisplayName(provider.Name()))+"\n"+estCostLine(lang, estimateImageCostUSD(provider.Name()))); err != nil {
		return err
	}

	u.runAsync(func() {
		u.generateImageAsync(ctx, chatID, lang, provider, variationIndex, clientID, user.ID, prompt, nil)
	})
	return nil
}

// generateDraftImage handles cbDraftImage taps: it generates one image with
// the default provider from a saved draft's stored image prompt and attaches
// it to the draft immediately, so Keep/Discard is the only decision left
// before the draft shows Publish/Schedule actions.
func (u *BotUseCase) generateDraftImage(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	draftID, err := strconv.ParseInt(strings.TrimSpace(payload), 10, 64)
	if err != nil {
		return fmt.Errorf("parse draft id from %q: %w", payload, err)
	}
	draft, lang, err := u.loadOwnedPostDraft(ctx, tgUser, draftID)
	if err != nil {
		return u.replyPostNotFound(chatID, lang, err)
	}
	if draft.Status == domain.PostDraftStatusPublished {
		return u.tg.SendMessage(chatID, i18n.T(lang, "post.not_found"))
	}

	provider, ok := u.defaultImageProvider()
	if !ok {
		return u.tg.SendMessage(chatID, i18n.T(lang, "image.provider_missing"))
	}
	prompt := strings.TrimSpace(draft.ImagePrompt)
	if prompt == "" {
		prompt = strings.TrimSpace(draft.Caption)
	}
	if prompt == "" {
		return u.tg.SendMessage(chatID, i18n.T(lang, "image.prompt_missing"))
	}

	if ok, err := u.ensureCredit(ctx, chatID, lang, draft.UserID, estimateImageCostUSD(provider.Name())); err != nil || !ok {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(lang, "image.generating", u.providerDisplayName(provider.Name()))+"\n"+estCostLine(lang, estimateImageCostUSD(provider.Name()))); err != nil {
		return err
	}

	postDraftID := draft.ID
	u.runAsync(func() {
		u.generateImageAsync(ctx, chatID, lang, provider, draft.Variation, draft.ClientID, draft.UserID, prompt, &postDraftID)
	})
	return nil
}

// generateImageAsync performs the actual ports.ImageProvider.GenerateImage
// call and persistence/reply, run on a background goroutine by
// generateImage (see runAsync) so the Telegram handler that triggered it
// isn't blocked on the provider round-trip. When postDraftID is non-nil the
// image is generated for an already-saved draft and attached immediately, so
// "Keep" only has to refresh the draft's publish actions.
func (u *BotUseCase) generateImageAsync(ctx context.Context, chatID int64, lang i18n.Language, provider ports.ImageProvider, variationIndex int, clientID, userID int64, prompt string, postDraftID *int64) {
	asset, err := provider.GenerateImage(ctx, ports.ImageGenerationRequest{Prompt: prompt, Lang: string(lang)})
	if err != nil {
		if handledErr := u.handleModerationGenerationError(ctx, chatID, lang, prompt, err); handledErr == nil {
			return
		}
		_ = errors.Join(fmt.Errorf("generate image: %w", err), u.tg.SendMessage(chatID, i18n.T(lang, "image.generation_failed")))
		return
	}

	absPath, err := u.imageStore.Save(asset.Data, asset.Extension)
	if err != nil {
		_ = u.tg.SendMessage(chatID, i18n.T(lang, "image.generation_failed"))
		return
	}

	record := &domain.GeneratedImage{
		ClientID:       clientID,
		UserID:         userID,
		VariationIndex: variationIndex,
		Provider:       provider.Name(),
		Prompt:         prompt,
		FilePath:       absPath,
		PostDraftID:    postDraftID,
		CostUSD:        asset.CostUSD,
		Status:         domain.ImageStatusCached,
	}
	if err := u.generatedImages.Create(ctx, record); err != nil {
		_ = u.tg.SendMessage(chatID, i18n.T(lang, "image.generation_failed"))
		return
	}

	caption := withActualCost(lang, i18n.T(lang, "image.generated_caption", u.providerDisplayName(provider.Name())), asset.CostUSD)
	rows := [][]ports.InlineButton{
		{
			{Text: i18n.T(lang, "button.keep_image"), CallbackData: fmt.Sprintf("%s:%d", cbImgKeep, record.ID)},
		},
		{
			{Text: i18n.T(lang, "button.discard_image"), CallbackData: fmt.Sprintf("%s:%d", cbImgDiscard, record.ID)},
		},
		{
			{Text: i18n.T(lang, "button.generate_video") + priceSuffix(estimateVideoCostUSD(ports.VideoProviderWan25, 0)), CallbackData: fmt.Sprintf("%s:%d:%s", cbVidGenerate, record.ID, ports.VideoProviderWan25)},
		},
	}
	_ = u.tg.SendPhotoWithInlineKeyboard(chatID, asset.Data, filepath.Base(absPath), caption, rows)
}

// startImageWizard begins the "Generate from examples"/"Edit image"
// conversation for a client, asking the user to upload their photo(s).
func (u *BotUseCase) startImageWizard(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64, mode imageWizardMode, providerName string) error {
	_, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}

	maxImages := ports.MaxEditImages
	promptKey := "wizard.image.start_from_examples"
	if mode == imageWizardModeEdit {
		maxImages = 1
		promptKey = "wizard.image.start_edit"
	}

	u.setImageWizard(chatID, &imageWizardState{
		mode:      mode,
		stage:     imageWizardStageCollectingPhotos,
		clientID:  clientID,
		userID:    user.ID,
		lang:      lang,
		maxImages: maxImages,

		providerName: providerName,
	})

	if mode == imageWizardModeEdit {
		return u.tg.SendMessage(chatID, i18n.T(lang, promptKey))
	}
	return u.tg.SendMessage(chatID, i18n.T(lang, promptKey, maxImages))
}

// HandleWizardPhoto feeds an uploaded photo into an in-progress
// imageWizardState, if one is active for the chat. It downloads the photo
// via ports.TelegramSender.DownloadFile, appends it to the wizard's
// collected images, and once the wizard's maxImages is reached (or the
// caller signals no more photos are coming via /done), asks for the
// prompt describing the desired result. It returns handled=false when
// there is no active image wizard so callers can fall back to default
// message handling.
func (u *BotUseCase) HandleWizardPhoto(ctx context.Context, chatID int64, fileID string) (handled bool, err error) {
	state, ok := u.getImageWizard(chatID)
	if !ok || state.stage != imageWizardStageCollectingPhotos {
		if handled, err := u.handleStandaloneVideoWizardPhoto(ctx, chatID, fileID); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handlePlanMedia(ctx, chatID, fileID, false); handled || err != nil {
			return handled, err
		}
		if handled, err := u.handleEditPostWizardMedia(ctx, chatID, fileID, false); handled || err != nil {
			return handled, err
		}
		return u.handlePostMediaUploadWizardPhoto(ctx, chatID, fileID)
	}

	data, err := u.tg.DownloadFile(fileID)
	if err != nil {
		log.Printf("image wizard: download photo failed for chat %d: %v", chatID, err)
		return true, fmt.Errorf("download wizard photo: %w", err)
	}
	log.Printf("image wizard: received photo for chat %d (%d bytes)", chatID, len(data))

	state.images = append(state.images, ports.ImageInput{
		Data:     data,
		Filename: fmt.Sprintf("photo-%d.jpg", len(state.images)+1),
	})

	if len(state.images) < state.maxImages {
		remaining := state.maxImages - len(state.images)
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.image.photo_received", len(state.images), remaining))
	}

	state.stage = imageWizardStageAwaitingPrompt
	return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.image.ask_prompt"))
}

// handleImageWizardText feeds free-text input into an in-progress
// imageWizardState, if one is active for the chat. While photos are still
// being collected, "/done" moves the wizard straight to the prompt step
// (useful for the single-photo "edit image" flow, or when fewer than 5
// example photos are enough); any other text is ignored until at least one
// photo has been uploaded. Once at least one photo is collected, any text
// is treated as the prompt that finishes the wizard.
func (u *BotUseCase) handleImageWizardText(ctx context.Context, chatID int64, text string) (handled bool, err error) {
	state, ok := u.getImageWizard(chatID)
	if !ok {
		return false, nil
	}

	trimmed := strings.TrimSpace(text)
	if strings.EqualFold(trimmed, "/cancel") {
		u.clearImageWizard(chatID)
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.cancelled"))
	}

	if state.stage == imageWizardStageCollectingPhotos {
		if strings.EqualFold(trimmed, "/done") {
			if len(state.images) == 0 {
				return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.image.need_at_least_one"))
			}
			state.stage = imageWizardStageAwaitingPrompt
			return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.image.ask_prompt"))
		}
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.image.awaiting_photos"))
	}

	u.clearImageWizard(chatID)
	return true, u.finishImageWizard(ctx, chatID, state, trimmed)
}

// finishImageWizard calls ports.ImageProvider.EditImage with the wizard's
// collected photos and prompt, then persists and replies with the result
// exactly like generateImage: Keep/Discard plus Generate Video buttons, so
// the resulting image flows into the same post/schedule/discard/save and
// image-to-video flux as any other generated image.
func (u *BotUseCase) finishImageWizard(ctx context.Context, chatID int64, state *imageWizardState, prompt string) error {
	provider := u.resolveImageProvider(state.providerName)
	if provider == nil {
		return fmt.Errorf("image provider %q not configured", state.providerName)
	}

	if ok, err := u.ensureCredit(ctx, chatID, state.lang, state.userID, estimateImageCostUSD(provider.Name())); err != nil || !ok {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "image.generating", u.providerDisplayName(provider.Name()))); err != nil {
		return err
	}

	u.runAsync(func() {
		// The request ctx may be cancelled once the update handler returns.
		u.finishImageWizardAsync(context.Background(), chatID, state, provider, prompt)
	})
	return nil
}

// finishImageWizardAsync performs the actual ports.ImageProvider.EditImage
// call and persistence/reply, run on a background goroutine by
// finishImageWizard (see runAsync).
func (u *BotUseCase) finishImageWizardAsync(ctx context.Context, chatID int64, state *imageWizardState, provider ports.ImageProvider, prompt string) {
	log.Printf("edit image: start chat=%d client=%d provider=%s photos=%d prompt_len=%d", chatID, state.clientID, provider.Name(), len(state.images), len(prompt))
	asset, err := provider.EditImage(ctx, ports.ImageEditRequest{
		Prompt: prompt,
		Lang:   string(state.lang),
		Images: state.images,
	})
	if err != nil {
		log.Printf("edit image: provider %s failed for chat %d: %v", provider.Name(), chatID, err)
		if handledErr := u.handleModerationGenerationError(ctx, chatID, state.lang, prompt, err); handledErr == nil {
			return
		}
		_ = errors.Join(fmt.Errorf("edit image: %w", err), u.tg.SendMessage(chatID, i18n.T(state.lang, "image.generation_failed")))
		return
	}

	log.Printf("edit image: provider returned %d bytes (ext %q) for chat %d", len(asset.Data), asset.Extension, chatID)
	absPath, err := u.imageStore.Save(asset.Data, asset.Extension)
	if err != nil {
		log.Printf("edit image: save image for chat %d: %v", chatID, err)
		_ = u.tg.SendMessage(chatID, i18n.T(state.lang, "image.generation_failed"))
		return
	}

	record := &domain.GeneratedImage{
		ClientID:       state.clientID,
		UserID:         state.userID,
		VariationIndex: imageVariationIndexStandalone,
		Provider:       provider.Name(),
		Prompt:         prompt,
		FilePath:       absPath,
		CostUSD:        asset.CostUSD,
		Status:         domain.ImageStatusCached,
	}
	if err := u.generatedImages.Create(ctx, record); err != nil {
		log.Printf("edit image: persist generated image for chat %d: %v", chatID, err)
		_ = u.tg.SendMessage(chatID, i18n.T(state.lang, "image.generation_failed"))
		return
	}

	caption := withActualCost(state.lang, i18n.T(state.lang, "image.generated_caption", u.providerDisplayName(provider.Name())), asset.CostUSD)
	rows := [][]ports.InlineButton{
		{
			{Text: i18n.T(state.lang, "button.discard_image"), CallbackData: fmt.Sprintf("%s:%d", cbImgDiscard, record.ID)},
		},
		{
			{Text: i18n.T(state.lang, "button.generate_video") + priceSuffix(estimateVideoCostUSD(ports.VideoProviderWan25, 0)), CallbackData: fmt.Sprintf("%s:%d:%s", cbVidGenerate, record.ID, ports.VideoProviderWan25)},
		},
	}
	if err := u.tg.SendPhotoWithInlineKeyboard(chatID, asset.Data, filepath.Base(absPath), caption, rows); err != nil {
		log.Printf("edit image: send photo to chat %d: %v", chatID, err)
	}
}

// keepImage handles cbImgKeep taps: it persists the post draft the image
// belongs to (if it wasn't saved yet) and links the image to it.
func (u *BotUseCase) keepImage(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	imageID, err := strconv.ParseInt(payload, 10, 64)
	if err != nil {
		return fmt.Errorf("parse image id from %q: %w", payload, err)
	}

	img, err := u.generatedImages.FindByID(ctx, imageID)
	if err != nil {
		if errors.Is(err, domain.ErrGeneratedImageNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "image.not_found"))
		}
		return fmt.Errorf("find generated image: %w", err)
	}

	postDraftID := int64(0)
	if img.PostDraftID != nil {
		postDraftID = *img.PostDraftID
	} else if img.VariationIndex == imageVariationIndexStandalone {
		draft := &domain.PostDraft{
			ClientID:    img.ClientID,
			UserID:      user.ID,
			Variation:   0,
			Caption:     img.Prompt,
			ImagePrompt: img.Prompt,
			Status:      "draft",
		}
		if err := u.postDrafts.Create(ctx, draft); err != nil {
			return fmt.Errorf("create draft from standalone image: %w", err)
		}
		postDraftID = draft.ID
	} else {
		draft, err := u.createPostDraftFromCache(ctx, chatID, user.ID, img.ClientID, img.VariationIndex)
		if err != nil {
			if errors.Is(err, errSessionExpired) {
				return u.tg.SendMessage(chatID, i18n.T(lang, "create_post.session_expired"))
			}
			return err
		}
		postDraftID = draft.ID
	}

	if err := u.generatedImages.AttachToPostDraft(ctx, imageID, postDraftID); err != nil {
		if errors.Is(err, domain.ErrGeneratedImageNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "image.not_found"))
		} else if errors.Is(err, domain.ErrPostDraftNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "post.not_found"))
		}
		return fmt.Errorf("attach image to post draft: %w", err)
	}

	// "Image kept" used to be a dead end. Refresh the draft instead so the
	// publish/schedule buttons are attached to the media the user just
	// approved — this is the last step between output and an actual post.
	client, err := u.clients.FindByID(ctx, img.ClientID)
	if err != nil {
		return u.tg.SendMessage(chatID, i18n.T(lang, "image.kept"))
	}
	draft, err := u.postDrafts.FindByID(ctx, postDraftID)
	if err != nil {
		return u.tg.SendMessage(chatID, i18n.T(lang, "image.kept"))
	}
	return u.sendPostDraftWithMedia(ctx, chatID, lang, *draft, client.HasLinkedInCredentials())
}

// removeImage handles both cbImgDelete (removing an image already attached
// to a saved post) and cbImgDiscard (dropping an image still sitting only
// in the wizard's cache). The underlying operation is identical — delete
// the DB row and the file on disk — but the localized reply differs so the
// user's mental model matches which case they were in.
func (u *BotUseCase) removeImage(ctx context.Context, chatID int64, tgUser TelegramUser, payload string, discard bool) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	imageID, err := strconv.ParseInt(payload, 10, 64)
	if err != nil {
		return fmt.Errorf("parse image id from %q: %w", payload, err)
	}

	img, err := u.generatedImages.FindByID(ctx, imageID)
	if err != nil {
		if errors.Is(err, domain.ErrGeneratedImageNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "image.not_found"))
		}
		return fmt.Errorf("find generated image: %w", err)
	}

	if err := u.generatedImages.Delete(ctx, imageID); err != nil {
		if errors.Is(err, domain.ErrGeneratedImageNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "image.not_found"))
		}
		return fmt.Errorf("delete generated image: %w", err)
	}
	if err := imagestore.Delete(img.FilePath); err != nil {
		return fmt.Errorf("delete generated image file: %w", err)
	}

	key := "image.deleted"
	if discard {
		key = "image.discarded"
	}
	return u.tg.SendMessage(chatID, i18n.T(lang, key))
}

// sendClientImages lists every generated image for a client (thumbnail +
// prompt + provider + status), each with the same Keep/Delete/Discard
// actions available right after generation.
func (u *BotUseCase) sendClientImages(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	_, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}

	images, err := u.generatedImages.ListByClientID(ctx, clientID)
	if err != nil {
		return fmt.Errorf("list generated images: %w", err)
	}

	if len(images) == 0 {
		return u.tg.SendMessage(chatID, i18n.T(lang, "image.none_yet"))
	}

	for _, img := range images {
		data, readErr := os.ReadFile(img.FilePath)
		if readErr != nil {
			// The file may have been removed out-of-band; skip it rather
			// than failing the whole listing.
			continue
		}

		caption := withActualCost(lang, i18n.T(lang, "image.list_caption", u.providerDisplayName(img.Provider), img.Status, img.Prompt), img.CostUSD)
		videoBtnRow := []ports.InlineButton{
			{Text: i18n.T(lang, "button.generate_video") + priceSuffix(estimateVideoCostUSD(ports.VideoProviderWan25, 0)), CallbackData: fmt.Sprintf("%s:%d:%s", cbVidGenerate, img.ID, ports.VideoProviderWan25)},
		}
		var rows [][]ports.InlineButton
		if img.Status == domain.ImageStatusSaved {
			rows = [][]ports.InlineButton{
				{{Text: i18n.T(lang, "button.delete_image"), CallbackData: fmt.Sprintf("%s:%d", cbImgDelete, img.ID)}},
				videoBtnRow,
			}
		} else if img.VariationIndex == imageVariationIndexStandalone {
			rows = [][]ports.InlineButton{
				{{Text: i18n.T(lang, "button.discard_image"), CallbackData: fmt.Sprintf("%s:%d", cbImgDiscard, img.ID)}},
				videoBtnRow,
			}
		} else {
			rows = [][]ports.InlineButton{
				{{Text: i18n.T(lang, "button.keep_image"), CallbackData: fmt.Sprintf("%s:%d", cbImgKeep, img.ID)}},
				{{Text: i18n.T(lang, "button.discard_image"), CallbackData: fmt.Sprintf("%s:%d", cbImgDiscard, img.ID)}},
				videoBtnRow,
			}
		}

		if err := u.tg.SendPhotoWithInlineKeyboard(chatID, data, filepath.Base(img.FilePath), caption, rows); err != nil {
			return err
		}
	}
	return nil
}

// generateVideo handles cbVidGenerate taps: it asks the user whether to use
// their own motion/negative prompts or to have the LLM generate them.
func (u *BotUseCase) generateVideo(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	imageID, _, err := parseVideoPayload(payload)
	if err != nil {
		return err
	}
	if _, err := u.generatedImages.FindByID(ctx, imageID); err != nil {
		if errors.Is(err, domain.ErrGeneratedImageNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "image.not_found"))
		}
		return fmt.Errorf("find generated image: %w", err)
	}
	if len(u.videoProviders) > 1 {
		rows := make([][]ports.InlineButton, 0, len(u.videoProviders))
		for _, name := range u.sortedVideoProviderNames() {
			rows = append(rows, []ports.InlineButton{{
				Text:         videoProviderButtonText(lang, name),
				CallbackData: fmt.Sprintf("%s:%d:%s", cbVidProvider, imageID, name),
			}})
		}
		return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "video.choose_provider"), rows)
	}
	return u.chooseVideoPromptMode(ctx, chatID, tgUser, payload)
}

// chooseVideoPromptMode asks whether to write the motion prompts manually or
// with AI; payload is "imageID:provider" so the chosen video model is
// carried through to the wizards.
func (u *BotUseCase) chooseVideoPromptMode(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	if _, _, err := parseVideoPayload(payload); err != nil {
		return err
	}
	rows := [][]ports.InlineButton{
		{{Text: i18n.T(lang, "button.video_custom_prompts"), CallbackData: fmt.Sprintf("%s:%s", cbVidGenCustom, payload)}},
		{{Text: i18n.T(lang, "button.video_auto_prompts"), CallbackData: fmt.Sprintf("%s:%s", cbVidGenAuto, payload)}},
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "video.choose_prompt_mode"), rows)
}

func parseVideoPayload(payload string) (int64, string, error) {
	parts := strings.SplitN(payload, ":", 2)
	if len(parts) != 2 {
		return 0, "", fmt.Errorf("invalid video generate payload: %q", payload)
	}
	imageID, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, "", fmt.Errorf("parse image id from %q: %w", payload, err)
	}
	return imageID, parts[1], nil
}

// generateVideoCustom handles cbVidGenCustom taps: it starts the
// imageToVideoWizard to collect the user's own motion/negative prompts.
func (u *BotUseCase) generateVideoCustom(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	imageID, providerName, err := parseVideoPayload(payload)
	if err != nil {
		return err
	}
	if _, err := u.generatedImages.FindByID(ctx, imageID); err != nil {
		if errors.Is(err, domain.ErrGeneratedImageNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "image.not_found"))
		}
		return fmt.Errorf("find generated image: %w", err)
	}
	return u.startImageToVideoWizard(ctx, chatID, imageID, tgUser, providerName)
}

// generateVideoAuto handles cbVidGenAuto taps: it asks the user for the
// video duration, after which the motion/negative prompts are deduced by the
// LLM from the image's prompt (see finishImageToVideoAuto).
func (u *BotUseCase) generateVideoAuto(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	imageID, providerName, err := parseVideoPayload(payload)
	if err != nil {
		return err
	}

	if _, err := u.generatedImages.FindByID(ctx, imageID); err != nil {
		if errors.Is(err, domain.ErrGeneratedImageNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "image.not_found"))
		}
		return fmt.Errorf("find generated image: %w", err)
	}

	// Ask for the duration first; finishImageToVideoAuto then generates the
	// prompts with the LLM and starts the video.
	u.setImageToVideoWizard(chatID, &imageToVideoWizardState{
		imageID: imageID,
		userID:  user.ID,
		lang:    lang,
		stage:   imageToVideoWizardStageAwaitingDuration,
		auto:    true,

		providerName: providerName,
	})
	return u.tg.SendMessage(chatID, i18n.T(lang, "wizard.imagevideo.ask_duration"))
}

// finishImageToVideoAuto runs once the user has picked a duration in the
// "AI prompts" flow: it asks the LLM for motion/negative prompts (falling
// back to ports.DefaultMotionPrompt on failure) and generates the video.
func (u *BotUseCase) finishImageToVideoAuto(ctx context.Context, chatID int64, state *imageToVideoWizardState) error {
	lang := state.lang
	img, err := u.generatedImages.FindByID(ctx, state.imageID)
	if err != nil {
		if errors.Is(err, domain.ErrGeneratedImageNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "image.not_found"))
		}
		return fmt.Errorf("find generated image: %w", err)
	}
	provider, err := u.videoProviderByName(state.providerName)
	if err != nil {
		return err
	}
	imageURL, err := u.resolvePublicImageURL(ctx, *img)
	if err != nil {
		log.Printf("resolve public image url for video (image %d): %v", state.imageID, err)
		return u.tg.SendMessage(chatID, i18n.T(lang, "video.generation_failed"))
	}
	if err := u.tg.SendMessage(chatID, i18n.T(lang, "video.generating_motion")); err != nil {
		return err
	}

	postContext := ""
	if cache, ok := u.getGeneratedPostIdeas(chatID); ok && cache.clientID == img.ClientID &&
		img.VariationIndex >= 0 && img.VariationIndex < len(cache.variations) {
		postContext = cache.variations[img.VariationIndex].Caption
	}

	state.img = img
	state.imageURL = imageURL
	state.provider = provider
	u.runAsync(func() {
		state.prompt = ports.DefaultMotionPrompt
		visionURL := u.presignMotionImageURL(ctx, *img, imageURL)
		motion, negative, err := u.llm.GenerateMotionPrompt(ctx, img.Prompt, postContext, visionURL)
		if err != nil || strings.TrimSpace(motion) == "" {
			log.Printf("generate motion prompt failed for image %d, falling back to default: %v", state.imageID, err)
		} else {
			state.prompt = motion
			state.negativePrompt = negative
		}
		u.setImageToVideoWizard(chatID, state)
		if err := u.sendVideoPromptReview(chatID, state, false); err != nil {
			log.Printf("send motion prompt review to chat %d: %v", chatID, err)
		}
	})
	return nil
}

// keepVideo handles cbVidKeep taps: it persists the post draft the video
// belongs to (if it wasn't saved yet) and links the video to it, mirroring
// keepImage.
func (u *BotUseCase) keepVideo(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	videoID, err := strconv.ParseInt(payload, 10, 64)
	if err != nil {
		return fmt.Errorf("parse video id from %q: %w", payload, err)
	}

	vid, err := u.generatedVideos.FindByID(ctx, videoID)
	if err != nil {
		if errors.Is(err, domain.ErrGeneratedVideoNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "video.not_found"))
		}
		return fmt.Errorf("find generated video: %w", err)
	}

	postDraftID := int64(0)
	if vid.PostDraftID != nil {
		postDraftID = *vid.PostDraftID
	} else if vid.VariationIndex == imageVariationIndexStandalone {
		draft := &domain.PostDraft{
			ClientID:    vid.ClientID,
			UserID:      user.ID,
			Variation:   0,
			Caption:     vid.Prompt,
			ImagePrompt: vid.Prompt,
			Status:      "draft",
		}
		if err := u.postDrafts.Create(ctx, draft); err != nil {
			return fmt.Errorf("create draft from standalone video: %w", err)
		}
		postDraftID = draft.ID
	} else {
		draft, err := u.createPostDraftFromCache(ctx, chatID, user.ID, vid.ClientID, vid.VariationIndex)
		if err != nil {
			if errors.Is(err, errSessionExpired) {
				return u.tg.SendMessage(chatID, i18n.T(lang, "create_post.session_expired"))
			}
			return err
		}
		postDraftID = draft.ID
	}

	if err := u.generatedVideos.AttachToPostDraft(ctx, videoID, postDraftID); err != nil {
		if errors.Is(err, domain.ErrGeneratedVideoNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "video.not_found"))
		} else if errors.Is(err, domain.ErrPostDraftNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "post.not_found"))
		}
		return fmt.Errorf("attach video to post draft: %w", err)
	}

	// "Video kept" used to be a dead end: no publish button, no way forward.
	// Show the draft instead, with the actions that turn the clip into a post.
	client, err := u.clients.FindByID(ctx, vid.ClientID)
	if err != nil {
		return u.tg.SendMessage(chatID, i18n.T(lang, "video.kept"))
	}
	draft, err := u.postDrafts.FindByID(ctx, postDraftID)
	if err != nil {
		return u.tg.SendMessage(chatID, i18n.T(lang, "video.kept"))
	}
	return u.sendPostDraftWithMedia(ctx, chatID, lang, *draft, client.HasLinkedInCredentials())
}

// removeVideo handles both cbVidDelete (removing a video already attached
// to a saved post) and cbVidDiscard (dropping a video still sitting only
// in the wizard's cache), mirroring removeImage.
func (u *BotUseCase) removeVideo(ctx context.Context, chatID int64, tgUser TelegramUser, payload string, discard bool) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	videoID, err := strconv.ParseInt(payload, 10, 64)
	if err != nil {
		return fmt.Errorf("parse video id from %q: %w", payload, err)
	}

	vid, err := u.generatedVideos.FindByID(ctx, videoID)
	if err != nil {
		if errors.Is(err, domain.ErrGeneratedVideoNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "video.not_found"))
		}
		return fmt.Errorf("find generated video: %w", err)
	}

	if err := u.generatedVideos.Delete(ctx, videoID); err != nil {
		if errors.Is(err, domain.ErrGeneratedVideoNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "video.not_found"))
		}
		return fmt.Errorf("delete generated video: %w", err)
	}
	if err := imagestore.Delete(vid.FilePath); err != nil {
		return fmt.Errorf("delete generated video file: %w", err)
	}

	key := "video.deleted"
	if discard {
		key = "video.discarded"
	}
	return u.tg.SendMessage(chatID, i18n.T(lang, key))
}

// sendClientVideos lists every generated video for a client, each with the
// same Keep/Delete/Discard actions available right after generation,
// mirroring sendClientImages.
func (u *BotUseCase) sendClientVideos(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	_, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}

	videos, err := u.generatedVideos.ListByClientID(ctx, clientID)
	if err != nil {
		return fmt.Errorf("list generated videos: %w", err)
	}

	if len(videos) == 0 {
		return u.tg.SendMessage(chatID, i18n.T(lang, "video.none_yet"))
	}

	for _, vid := range videos {
		data, readErr := os.ReadFile(vid.FilePath)
		if readErr != nil {
			// The file may have been removed out-of-band; skip it rather
			// than failing the whole listing.
			continue
		}

		caption := withActualCost(lang, i18n.T(lang, "video.list_caption", u.providerDisplayName(vid.Provider), vid.Status, vid.Prompt), vid.CostUSD)
		var rows [][]ports.InlineButton
		if vid.Status == domain.VideoStatusSaved {
			rows = [][]ports.InlineButton{
				{{Text: i18n.T(lang, "button.delete_video"), CallbackData: fmt.Sprintf("%s:%d", cbVidDelete, vid.ID)}},
			}
		} else {
			rows = [][]ports.InlineButton{
				{{Text: i18n.T(lang, "button.keep_video"), CallbackData: fmt.Sprintf("%s:%d", cbVidKeep, vid.ID)}},
				{{Text: i18n.T(lang, "button.discard_video"), CallbackData: fmt.Sprintf("%s:%d", cbVidDiscard, vid.ID)}},
			}
		}

		if err := u.tg.SendVideoWithInlineKeyboard(chatID, data, filepath.Base(vid.FilePath), caption, rows); err != nil {
			return err
		}
	}
	return nil
}

// loadOwnedPostDraft fetches a post draft and verifies it belongs to the
// requesting Telegram user, returning domain.ErrPostDraftNotFound otherwise
// so it is indistinguishable from a missing draft to the caller. It also
// returns the requesting user's preferred language for rendering replies.
func (u *BotUseCase) loadOwnedPostDraft(ctx context.Context, tgUser TelegramUser, postID int64) (*domain.PostDraft, i18n.Language, error) {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return nil, i18n.Default, fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	draft, err := u.postDrafts.FindByID(ctx, postID)
	if err != nil {
		return nil, lang, err
	}

	if draft.UserID != user.ID {
		return nil, lang, domain.ErrPostDraftNotFound
	}

	return draft, lang, nil
}

func (u *BotUseCase) replyPostNotFound(chatID int64, lang i18n.Language, err error) error {
	if errors.Is(err, domain.ErrPostDraftNotFound) {
		return u.tg.SendMessage(chatID, i18n.T(lang, "post.not_found"))
	}
	return fmt.Errorf("load post draft: %w", err)
}

// sendClientPosts lists every saved post draft for a client (caption,
// hashtags and status), together with any images and videos already
// attached to it, each with its own delete action so users can review and
// clean up what's been generated for a client's posts at any time.
// postMediaItem is a single already-read image or video attached to a post
// draft, ready to be sent to Telegram; used by sendPostDraftWithMedia to
// determine which item is actually the last one sent (a file may have been
// removed out-of-band, so that isn't necessarily the last item of either
// the images or videos slice).
type postMediaItem struct {
	isVideo  bool
	data     []byte
	filename string
	caption  string
}

// sendPostDraftWithMedia renders a single post draft: its caption/
// hashtags/status as a text message, then every image and video already
// attached to it (if any, images first), finishing with Publish/Schedule
// actions (when the draft has at least one attached image or video and
// isn't already published) and a delete button that removes the draft and
// all of its attached images/videos (both the DB rows and the files on
// disk).
func (u *BotUseCase) sendPostDraftWithMedia(ctx context.Context, chatID int64, lang i18n.Language, draft domain.PostDraft, linkedinConnected bool) error {
	images, err := u.generatedImages.ListByPostDraftID(ctx, draft.ID)
	if err != nil {
		return fmt.Errorf("list images for post draft: %w", err)
	}

	videos, err := u.generatedVideos.ListByPostDraftID(ctx, draft.ID)
	if err != nil {
		return fmt.Errorf("list videos for post draft: %w", err)
	}

	text := withActualCost(lang, i18n.T(lang, "post.list_caption", draft.Status, formatDraftCaptions(draft, 280), strings.TrimSpace(draft.Hashtags)), draft.CostUSD)
	// Say what media the draft has (or lacks). Without this a draft with no
	// image simply showed fewer buttons than the one next to it, which reads as
	// a broken screen instead of "Instagram and TikTok need media".
	hasMedia := len(images) > 0 || len(videos) > 0
	text += "\n\n" + postMediaLine(lang, len(images), len(videos))
	editButton := ports.InlineButton{Text: i18n.T(lang, "button.edit_post"), CallbackData: fmt.Sprintf("%s:%d", cbPostEdit, draft.ID)}
	deleteRow := [][]ports.InlineButton{
		{{Text: i18n.T(lang, "button.delete_post"), CallbackData: fmt.Sprintf("%s:%d", cbPostRemove, draft.ID)}},
	}
	if draft.Status != domain.PostDraftStatusPublished {
		deleteRow = [][]ports.InlineButton{{editButton}, deleteRow[0]}
	}

	linkedinButton := ports.InlineButton{Text: i18n.T(lang, "button.publish_linkedin"), CallbackData: fmt.Sprintf("%s:%d", cbPostPublishLinkedIn, draft.ID)}

	if !hasMedia {
		// Without media only LinkedIn can publish the draft, but the user
		// still needs an obvious next step: generate the image that turns
		// this caption into an Instagram/TikTok post. This one button is
		// the bridge from "Draft saved" to actually publishing.
		text += "\n\n" + i18n.T(lang, "post.no_media_hint")
		rows := [][]ports.InlineButton{}
		if provider, ok := u.defaultImageProvider(); ok && draft.Status != domain.PostDraftStatusPublished {
			rows = append(rows, []ports.InlineButton{{
				Text:         i18n.T(lang, "button.add_image") + priceSuffix(estimateImageCostUSD(provider.Name())),
				CallbackData: fmt.Sprintf("%s:%d", cbDraftImage, draft.ID),
			}})
		}
		if linkedinConnected && draft.Status != domain.PostDraftStatusPublished {
			rows = append(rows, []ports.InlineButton{linkedinButton})
		}
		rows = append(rows, deleteRow...)
		return u.tg.SendMessageWithInlineKeyboard(chatID, text, rows)
	}

	lastRows := deleteRow
	if draft.Status != domain.PostDraftStatusPublished {
		publishRow := []ports.InlineButton{
			{Text: i18n.T(lang, "button.publish_instagram"), CallbackData: fmt.Sprintf("%s:%d", cbPostPublish, draft.ID)},
			{Text: i18n.T(lang, "button.publish_tiktok"), CallbackData: fmt.Sprintf("%s:%d", cbPostPublishTikTok, draft.ID)},
		}
		if linkedinConnected {
			publishRow = append(publishRow, linkedinButton)
		}
		managementRow := []ports.InlineButton{}
		if draft.Status != domain.PostDraftStatusScheduled {
			managementRow = append(managementRow, ports.InlineButton{
				Text:         i18n.T(lang, "button.schedule_post"),
				CallbackData: fmt.Sprintf("%s:%d", cbPostSchedule, draft.ID),
			})
		}
		managementRow = append(managementRow, editButton, ports.InlineButton{
			Text:         i18n.T(lang, "button.delete_post"),
			CallbackData: fmt.Sprintf("%s:%d", cbPostRemove, draft.ID),
		})
		lastRows = [][]ports.InlineButton{publishRow, managementRow}
	}

	var items []postMediaItem
	for _, img := range images {
		data, readErr := os.ReadFile(img.FilePath)
		if readErr != nil {
			// The file may have been removed out-of-band; skip it rather
			// than failing the whole listing.
			continue
		}
		items = append(items, postMediaItem{data: data, filename: filepath.Base(img.FilePath), caption: actualCostLine(lang, img.CostUSD)})
	}
	for _, vid := range videos {
		data, readErr := os.ReadFile(vid.FilePath)
		if readErr != nil {
			continue
		}
		items = append(items, postMediaItem{isVideo: true, data: data, filename: filepath.Base(vid.FilePath), caption: actualCostLine(lang, vid.CostUSD)})
	}

	// Media first, then the caption card with its actions: the buttons must
	// not depend on a media message succeeding, and a failed photo used to
	// abort the whole card (leaving a draft with no way to publish it).
	var mediaErr error
	for _, item := range items {
		if item.isVideo {
			if err := u.tg.SendVideoWithInlineKeyboard(chatID, item.data, item.filename, item.caption, nil); err != nil {
				mediaErr = err
				continue
			}
		} else {
			if err := u.tg.SendPhotoWithInlineKeyboard(chatID, item.data, item.filename, item.caption, nil); err != nil {
				mediaErr = err
			}
		}
	}
	if mediaErr != nil {
		log.Printf("send draft media (draft %d): %v", draft.ID, mediaErr)
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, text, lastRows)
}

func (u *BotUseCase) sendPostRemoveConfirmation(ctx context.Context, chatID int64, tgUser TelegramUser, postID int64) error {
	draft, lang, err := u.loadOwnedPostDraft(ctx, tgUser, postID)
	if err != nil {
		return u.replyPostNotFound(chatID, lang, err)
	}

	rows := [][]ports.InlineButton{
		{
			{Text: i18n.T(lang, "button.confirm_remove"), CallbackData: fmt.Sprintf("%s:%d", cbPostRemoveConfirm, draft.ID)},
			{Text: i18n.T(lang, "button.cancel"), CallbackData: fmt.Sprintf("%s:%d", cbClientPosts, draft.ClientID)},
		},
	}

	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "post.remove_confirm"), rows)
}

// deletePostDraftAssets deletes every generated image and video attached to
// the given post draft, removing both the generated_images/
// generated_videos DB rows and their files on disk. The draft row itself is
// left untouched: callers that only remove a single draft (removePostDraft)
// delete it right after, while callers cascading through every draft owned
// by a client (removeClientAssets) delete each draft as they go.
func (u *BotUseCase) deletePostDraftAssets(ctx context.Context, postDraftID int64) error {
	images, err := u.generatedImages.ListByPostDraftID(ctx, postDraftID)
	if err != nil {
		return fmt.Errorf("list images for post draft: %w", err)
	}

	for _, img := range images {
		if err := u.generatedImages.Delete(ctx, img.ID); err != nil && !errors.Is(err, domain.ErrGeneratedImageNotFound) {
			return fmt.Errorf("delete generated image: %w", err)
		}
		if err := imagestore.Delete(img.FilePath); err != nil {
			return fmt.Errorf("delete generated image file: %w", err)
		}
	}

	videos, err := u.generatedVideos.ListByPostDraftID(ctx, postDraftID)
	if err != nil {
		return fmt.Errorf("list videos for post draft: %w", err)
	}

	for _, vid := range videos {
		if err := u.generatedVideos.Delete(ctx, vid.ID); err != nil && !errors.Is(err, domain.ErrGeneratedVideoNotFound) {
			return fmt.Errorf("delete generated video: %w", err)
		}
		if err := imagestore.Delete(vid.FilePath); err != nil {
			return fmt.Errorf("delete generated video file: %w", err)
		}
	}

	return nil
}

// removePostDraft deletes a post draft along with every generated image
// and video attached to it, removing both the generated_images/
// generated_videos DB rows and their files on disk before deleting the
// post_drafts row itself.
func (u *BotUseCase) removePostDraft(ctx context.Context, cb CallbackQuery, postID int64) error {
	chatID, tgUser := cb.ChatID, cb.TelegramUser
	draft, lang, err := u.loadOwnedPostDraft(ctx, tgUser, postID)
	if err != nil {
		return u.replyPostNotFound(chatID, lang, err)
	}

	if err := u.deletePostDraftAssets(ctx, draft.ID); err != nil {
		return err
	}

	if err := u.postDrafts.Delete(ctx, draft.ID); err != nil {
		if errors.Is(err, domain.ErrPostDraftNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(lang, "post.not_found"))
		}
		return fmt.Errorf("delete post draft: %w", err)
	}

	// Remove the confirmation prompt instead of re-rendering the post list
	// to avoid spamming the chat.
	var delErr error
	if cb.MessageID != 0 {
		delErr = u.tg.DeleteMessage(chatID, cb.MessageID)
	}
	ackErr := u.tg.AnswerCallbackQuery(cb.ID, "✅ "+i18n.T(lang, "post.removed"))
	return errors.Join(delErr, ackErr)
}

// removeClientAssets deletes every post draft owned by clientID (including
// each draft's attached generated images/videos and their on-disk files,
// via deletePostDraftAssets), then removes any remaining images/videos
// belonging to the client that were never attached to a post draft (e.g.
// left in the wizard's "cached" state without being kept or discarded).
//
// It exists so that removing a client doesn't leave orphaned rows/files
// behind: since clients are already soft-deleted (see the clients.deleted_at
// column), removing one no longer triggers the database's
// ON DELETE CASCADE, which would otherwise have cleaned up its post drafts,
// images, and videos automatically.
func (u *BotUseCase) removeClientAssets(ctx context.Context, clientID int64) error {
	drafts, err := u.postDrafts.ListByClientID(ctx, clientID)
	if err != nil {
		return fmt.Errorf("list post drafts for client: %w", err)
	}

	for _, draft := range drafts {
		if err := u.deletePostDraftAssets(ctx, draft.ID); err != nil {
			return err
		}
		if err := u.postDrafts.Delete(ctx, draft.ID); err != nil && !errors.Is(err, domain.ErrPostDraftNotFound) {
			return fmt.Errorf("delete post draft: %w", err)
		}
	}

	images, err := u.generatedImages.ListByClientID(ctx, clientID)
	if err != nil {
		return fmt.Errorf("list images for client: %w", err)
	}

	for _, img := range images {
		if err := u.generatedImages.Delete(ctx, img.ID); err != nil && !errors.Is(err, domain.ErrGeneratedImageNotFound) {
			return fmt.Errorf("delete generated image: %w", err)
		}
		if err := imagestore.Delete(img.FilePath); err != nil {
			return fmt.Errorf("delete generated image file: %w", err)
		}
	}

	videos, err := u.generatedVideos.ListByClientID(ctx, clientID)
	if err != nil {
		return fmt.Errorf("list videos for client: %w", err)
	}

	for _, vid := range videos {
		if err := u.generatedVideos.Delete(ctx, vid.ID); err != nil && !errors.Is(err, domain.ErrGeneratedVideoNotFound) {
			return fmt.Errorf("delete generated video: %w", err)
		}
		if err := imagestore.Delete(vid.FilePath); err != nil {
			return fmt.Errorf("delete generated video file: %w", err)
		}
	}

	return nil
}

// publishPostDraft publishes a saved post draft to Instagram via
// ports.SocialPublisher. When the draft has an attached video, it takes
// precedence over any attached image and is published as a Reel (a video
// is generated from an image, so the video is the more "final" content);
// otherwise the first attached image is published as a regular photo post.
// Either way it resolves a publicly reachable HTTPS URL for the media
// (uploading it through ports.ObjectStorage if configured), calls the
// publisher, marks the draft as published, and replies with the Instagram
// media ID.
// tiktokPublishProblem maps a TikTok API error code to an explanation the user
// can act on. Returns ok=false for anything unrecognised, so the caller falls
// back to the generic failure message.
func (u *BotUseCase) tiktokPublishProblem(lang i18n.Language, err error) (string, bool) {
	var coded interface{ TikTokCode() string }
	if !errors.As(err, &coded) {
		return "", false
	}
	switch coded.TikTokCode() {
	case "unaudited_client_can_only_post_to_private_accounts":
		return i18n.T(lang, "post.publish_tiktok_unaudited"), true
	case "scope_not_authorized":
		return i18n.T(lang, "post.publish_tiktok_scope"), true
	case "spam_risk_too_many_posts":
		return i18n.T(lang, "post.publish_tiktok_rate_limited"), true
	}
	return "", false
}

// replyPublishNeedsMedia answers a publish attempt on a draft without media: the
// warning alone left users stuck, so the draft card follows with the button that
// generates the missing image.
func (u *BotUseCase) replyPublishNeedsMedia(ctx context.Context, chatID int64, lang i18n.Language, draft domain.PostDraft, client *domain.Client) error {
	if err := u.tg.SendMessage(chatID, i18n.T(lang, "post.publish_missing_media")); err != nil {
		return err
	}
	return u.sendPostDraftWithMedia(ctx, chatID, lang, draft, client.HasLinkedInCredentials())
}

func (u *BotUseCase) publishPostDraft(ctx context.Context, chatID int64, tgUser TelegramUser, postID int64, platform string) error {
	draft, lang, err := u.loadOwnedPostDraft(ctx, tgUser, postID)
	if err != nil {
		return u.replyPostNotFound(chatID, lang, err)
	}

	if draft.Status == domain.PostDraftStatusPublished {
		return u.tg.SendMessage(chatID, i18n.T(lang, "post.already_published"))
	}

	client, err := u.clients.FindByID(ctx, draft.ClientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}

	switch platform {
	case ports.PublisherTikTok:
		if !client.HasTikTokCredentials() {
			return u.tg.SendMessage(chatID, i18n.T(lang, "post.publish_missing_credentials", ports.PlatformLabel(platform)))
		}
	case ports.PublisherLinkedIn:
		if !client.HasLinkedInCredentials() {
			return u.tg.SendMessage(chatID, i18n.T(lang, "post.publish_missing_credentials", ports.PlatformLabel(platform)))
		}
	default:
		platform = ports.PublisherInstagram
		if !client.HasInstagramCredentials() {
			return u.tg.SendMessage(chatID, i18n.T(lang, "post.publish_missing_credentials", ports.PlatformLabel(platform)))
		}
	}

	publisher := u.publishers[platform]
	if publisher == nil {
		return u.tg.SendMessage(chatID, i18n.T(lang, "post.publish_not_configured"))
	}

	videos, err := u.generatedVideos.ListByPostDraftID(ctx, draft.ID)
	if err != nil {
		return fmt.Errorf("list videos for post draft: %w", err)
	}

	images, err := u.generatedImages.ListByPostDraftID(ctx, draft.ID)
	if err != nil {
		return fmt.Errorf("list images for post draft: %w", err)
	}

	// LinkedIn is the only platform that can publish a text-only post.
	if len(videos) == 0 && len(images) == 0 && platform != ports.PublisherLinkedIn {
		return u.replyPublishNeedsMedia(ctx, chatID, lang, *draft, client)
	}

	if platform == ports.PublisherTikTok && len(videos) == 0 {
		return u.replyPublishNeedsMedia(ctx, chatID, lang, *draft, client)
	}

	opts := ports.PublishOptions{}
	if len(videos) > 0 {
		videoURL, err := u.resolvePublicVideoURL(ctx, videos[0])
		if err != nil {
			return fmt.Errorf("resolve public video url: %w", err)
		}
		opts.VideoURL = videoURL
		// TikTok only accepts a PULL_FROM_URL source from a domain verified in
		// its developer portal, and these clips live on object storage, so hand
		// it the bytes instead (FILE_UPLOAD). Other publishers ignore this.
		if platform == ports.PublisherTikTok {
			data, readErr := os.ReadFile(videos[0].FilePath)
			if readErr != nil {
				log.Printf("read video %d for tiktok upload: %v", videos[0].ID, readErr)
			} else {
				opts.VideoData = data
			}
		}
	} else if len(images) > 0 {
		imageURL, err := u.resolvePublicImageURL(ctx, images[0])
		if err != nil {
			return fmt.Errorf("resolve public image url: %w", err)
		}
		opts.ImageURL = imageURL
	}

	// Omni-Channel Splitter: use the platform-specific caption variant,
	// falling back to the generic caption for older drafts.
	opts.Caption = draft.CaptionFor(platform)

	mediaID, err := publisher.PublishPost(ctx, client, opts)
	// A restricted-visibility publish is a success with a caveat, not a
	// failure: TikTok accepts the post but only the author can see it until
	// the app's Content Posting audit is granted. Saying "published" and
	// nothing else would leave the user believing the post is public.
	var privateVis *ports.PrivateVisibilityError
	if err != nil && !errors.As(err, &privateVis) {
		// A TikTok business error explains itself better than "try again":
		// surface the actionable ones instead of a generic failure.
		if msg, ok := u.tiktokPublishProblem(lang, err); ok {
			return u.tg.SendMessage(chatID, msg)
		}
		failKey := "post.publish_failed"
		if errors.Is(err, ports.ErrPublisherAuthExpired) {
			failKey = "post.publish_token_expired"
		}
		log.Printf("publish post to %s failed for post draft %d (chat %d): %v", platform, postID, chatID, err)
		return errors.Join(
			u.tg.SendMessage(chatID, i18n.T(lang, failKey, ports.PlatformLabel(platform))),
			fmt.Errorf("publish post to %s: %w", platform, err),
		)
	}

	if err := u.postDrafts.UpdateStatus(ctx, draft.ID, domain.PostDraftStatusPublished); err != nil {
		return fmt.Errorf("update post draft status: %w", err)
	}

	if privateVis != nil {
		return u.tg.SendMessage(chatID, i18n.T(lang, "post.published_private", ports.PlatformLabel(platform)))
	}
	return u.tg.SendMessage(chatID, i18n.T(lang, "post.published", ports.PlatformLabel(platform), mediaID))
}

// startScheduleWizard begins the "Schedule Post" conversation for a saved
// post draft, prompting for a future date/time in "YYYY-MM-DD HH:MM" format
// interpreted in the user's timezone. Users who haven't chosen a timezone are
// asked to pick one first.
func (u *BotUseCase) startScheduleWizard(ctx context.Context, chatID int64, tgUser TelegramUser, postID int64) error {
	draft, lang, err := u.loadOwnedPostDraft(ctx, tgUser, postID)
	if err != nil {
		return u.replyPostNotFound(chatID, lang, err)
	}

	if draft.Status == domain.PostDraftStatusPublished {
		return u.tg.SendMessage(chatID, i18n.T(lang, "post.already_published"))
	}
	if draft.Status == domain.PostDraftStatusScheduled {
		return u.tg.SendMessage(chatID, i18n.T(lang, "post.already_scheduled"))
	}
	if u.jobs == nil {
		return u.tg.SendMessage(chatID, i18n.T(lang, "post.schedule_not_configured"))
	}

	tzName := ""
	if u.accounts != nil {
		if tzName, err = u.userTimezone(ctx, draft.UserID); err != nil {
			return err
		}
		if tzName == "" {
			return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "timezone.required"), timezonePicker())
		}
	}
	loc := domain.LoadTimezone(tzName)
	u.setScheduleWizard(chatID, &scheduleWizardState{postDraftID: draft.ID, lang: lang, loc: loc})
	return u.tg.SendMessage(chatID, i18n.T(lang, "wizard.schedule.prompt", loc.String()))
}

// handleScheduleWizardText feeds free-text input into an in-progress
// "Schedule Post" wizard, if one is active for the chat.
func (u *BotUseCase) handleScheduleWizardText(ctx context.Context, chatID int64, text string) (handled bool, err error) {
	state, ok := u.getScheduleWizard(chatID)
	if !ok {
		return false, nil
	}

	trimmed := strings.TrimSpace(text)
	if strings.EqualFold(trimmed, "/cancel") {
		u.clearScheduleWizard(chatID)
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.cancelled"))
	}

	scheduledAt, parseErr := parseScheduleTime(trimmed, state.loc)
	if parseErr != nil {
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.schedule.invalid_format"))
	}
	if !scheduledAt.After(time.Now().UTC()) {
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.schedule.must_be_future"))
	}

	u.clearScheduleWizard(chatID)
	return true, u.finishScheduleWizard(ctx, chatID, state, scheduledAt)
}

// parseScheduleTime accepts "YYYY-MM-DD HH:MM" (24h clock) in loc as the
// single supported schedule input format and returns the instant in UTC.
func parseScheduleTime(text string, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	t, err := time.ParseInLocation("2006-01-02 15:04", text, loc)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

// finishScheduleWizard transactionally marks the draft as scheduled and
// enqueues a background job to publish it at scheduledAt (transactional
// outbox pattern): the draft update and the job insert commit or roll back
// together, so a crash between the two can never leave a "scheduled" draft
// with no job behind it, or vice versa.
func (u *BotUseCase) finishScheduleWizard(ctx context.Context, chatID int64, state *scheduleWizardState, scheduledAt time.Time) error {
	err := u.postDrafts.Schedule(ctx, state.postDraftID, scheduledAt, chatID, func(ctx context.Context, tx *sql.Tx) (int64, error) {
		return u.jobs.EnqueuePublishPost(ctx, tx, state.postDraftID, chatID, "", scheduledAt)
	})
	if err != nil {
		if errors.Is(err, domain.ErrPostDraftNotFound) {
			return u.tg.SendMessage(chatID, i18n.T(state.lang, "post.not_found"))
		}
		return fmt.Errorf("schedule post draft: %w", err)
	}

	return u.tg.SendMessage(chatID, i18n.T(state.lang, "post.scheduled", scheduledAt.In(scheduleLocation(state)).Format("2006-01-02 15:04 MST")))
}

// resolvePublicImageURL returns an HTTPS URL Meta's Graph API (or a
// video-generation provider like Wan 2.5) can fetch for img. Neither can
// access local file paths, so if a ports.ObjectStorage adapter is
// configured, the image is uploaded through it; otherwise an error is
// returned explaining that image hosting isn't configured.
func (u *BotUseCase) resolvePublicImageURL(ctx context.Context, img domain.GeneratedImage) (string, error) {
	if u.objectStorage == nil {
		return "", fmt.Errorf("no object storage adapter configured: cannot produce a public URL for a local image; configure S3_BUCKET/S3_PUBLIC_BASE_URL")
	}

	data, err := os.ReadFile(img.FilePath)
	if err != nil {
		return "", fmt.Errorf("read generated image file: %w", err)
	}

	ext := filepath.Ext(img.FilePath)
	contentType := "image/png"
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		contentType = "image/jpeg"
	case ".webp":
		contentType = "image/webp"
	}

	return u.objectStorage.UploadPublic(ctx, generatedImageObjectKey(img), data, contentType)
}

// generatedImageObjectKey is the object-storage key a generated image is
// uploaded under by resolvePublicImageURL.
func generatedImageObjectKey(img domain.GeneratedImage) string {
	return fmt.Sprintf("generated-images/%d/%s", img.ClientID, filepath.Base(img.FilePath))
}

// motionImagePresignTTL is how long the presigned image URL handed to the
// vision LLM stays valid.
const motionImagePresignTTL = 15 * time.Minute

// presignMotionImageURL returns a temporary presigned URL for the already
// uploaded source image so the vision LLM can fetch it. On failure it falls
// back to fallbackURL (the already-uploaded public URL).
func (u *BotUseCase) presignMotionImageURL(ctx context.Context, img domain.GeneratedImage, fallbackURL string) string {
	if u.objectStorage == nil {
		return fallbackURL
	}
	url, err := u.objectStorage.PresignGetURL(ctx, generatedImageObjectKey(img), motionImagePresignTTL)
	if err != nil || url == "" {
		log.Printf("presign image url for motion prompt (image %d): %v", img.ID, err)
		return fallbackURL
	}
	return url
}

// resolvePublicVideoURL returns an HTTPS URL Meta's Graph API can fetch for
// vid, mirroring resolvePublicImageURL: local file paths aren't reachable,
// so if a ports.ObjectStorage adapter is configured, the video is uploaded
// through it; otherwise an error is returned explaining that video hosting
// isn't configured.
func (u *BotUseCase) resolvePublicVideoURL(ctx context.Context, vid domain.GeneratedVideo) (string, error) {
	if u.objectStorage == nil {
		return "", fmt.Errorf("no object storage adapter configured: cannot produce a public URL for a local video; configure S3_BUCKET/S3_PUBLIC_BASE_URL")
	}

	data, err := os.ReadFile(vid.FilePath)
	if err != nil {
		return "", fmt.Errorf("read generated video file: %w", err)
	}

	ext := filepath.Ext(vid.FilePath)
	contentType := "video/mp4"
	switch strings.ToLower(ext) {
	case ".mov":
		contentType = "video/quicktime"
	case ".webm":
		contentType = "video/webm"
	}

	key := fmt.Sprintf("generated-videos/%d/%s", vid.ClientID, filepath.Base(vid.FilePath))
	return u.objectStorage.UploadPublic(ctx, key, data, contentType)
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

// clientFieldDefault is the value used when a user sends /skip at a brand
// wizard step. Defaults are deliberately generic but valid: a brand with
// "general content" still generates usable posts, whereas a brand named
// "/skip" or with content language "/skip" does not.
// applyQuickWizardDefaults fills whatever the one-question first-run wizard did
// not ask about. The brand name is derived from the description so the chat does
// not end up with five clients all called "My brand"; it stays editable from the
// brand menu.
func applyQuickWizardDefaults(draft *domain.Client, lang i18n.Language) {
	if strings.TrimSpace(draft.Name) == "" {
		// Skipping the question leaves the generic material default, which
		// would make a brand literally called "general content".
		if strings.EqualFold(strings.TrimSpace(draft.Material), clientFieldDefault(fieldMaterial, lang)) {
			draft.Name = clientFieldDefault(fieldName, lang)
		} else {
			draft.Name = brandNameFromMaterial(draft.Material, lang)
		}
	}
	if strings.TrimSpace(draft.Goals) == "" {
		draft.Goals = clientFieldDefault(fieldGoals, lang)
	}
	if strings.TrimSpace(draft.Platform) == "" {
		// The two platforms the bot can actually publish to. Picking a
		// platform the user cannot connect is a worse default than this.
		draft.Platform = "instagram tiktok"
	}
	if strings.TrimSpace(draft.Language) == "" {
		draft.Language = string(lang)
	}
}

// brandNameFromMaterial turns "I sell specialty coffee beans in Madrid" into a
// short label for the brand. Falls back to the localized default when there is
// nothing usable.
func brandNameFromMaterial(material string, lang i18n.Language) string {
	fields := strings.Fields(strings.TrimSpace(material))
	if len(fields) == 0 {
		return clientFieldDefault(fieldName, lang)
	}
	name := strings.Join(fields, " ")
	if r := []rune(name); len(r) > 40 {
		name = strings.TrimSpace(string(r[:40]))
	}
	if name == "" {
		return clientFieldDefault(fieldName, lang)
	}
	return name
}

func clientFieldDefault(field clientWizardField, lang i18n.Language) string {
	switch field {
	case fieldName:
		return i18n.T(lang, "wizard.default.name")
	case fieldMaterial:
		return i18n.T(lang, "wizard.default.material")
	case fieldGoals:
		return i18n.T(lang, "wizard.default.goals")
	case fieldPlatform:
		return "instagram"
	case fieldLanguage:
		return string(lang)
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
		c.Name, orDash(c.Material), orDash(c.Goals), orDash(c.Platform), orDash(c.Language), c.Status) +
		i18n.T(lang, "client.profile_connections", instagramStatus(lang, c), tiktokStatus(lang, c)) +
		i18n.T(lang, "client.profile_linkedin", linkedinStatus(lang, c))
}

// linkedinStatus describes the LinkedIn connection and when its (non
// refreshable, ~60-day) access token expires.
func linkedinStatus(lang i18n.Language, c domain.Client) string {
	if !c.HasLinkedInCredentials() {
		return i18n.T(lang, "client.connection_none")
	}
	if c.LinkedInTokenExpiresAt == nil {
		return i18n.T(lang, "client.linkedin_status_noexpiry")
	}
	return i18n.T(lang, "client.linkedin_status", c.LinkedInTokenExpiresAt.UTC().Format("2006-01-02 15:04 UTC"))
}

func instagramStatus(lang i18n.Language, c domain.Client) string {
	if c.HasInstagramCredentials() {
		return i18n.T(lang, "client.connection_connected")
	}
	return i18n.T(lang, "client.connection_none")
}

// tiktokStatus describes the TikTok connection, including when the access
// token (and, for OAuth connections, the refresh token) expires.
func tiktokStatus(lang i18n.Language, c domain.Client) string {
	if !c.HasTikTokCredentials() {
		return i18n.T(lang, "client.connection_none")
	}
	const layout = "2006-01-02 15:04 UTC"
	if c.TikTokTokenExpiresAt == nil {
		return i18n.T(lang, "client.tiktok_status_noexpiry")
	}
	access := c.TikTokTokenExpiresAt.UTC().Format(layout)
	if c.TikTokRefreshToken != nil && *c.TikTokRefreshToken != "" && c.TikTokRefreshTokenExpiresAt != nil {
		return i18n.T(lang, "client.tiktok_status", access, c.TikTokRefreshTokenExpiresAt.UTC().Format("2006-01-02"))
	}
	return i18n.T(lang, "client.tiktok_status_manual", access)
}

// FormatImageModelName turns an IMAGE_MODEL id into a user-facing label,
// e.g. "gpt-image-2" -> "GPT Image 2", "dall-e-3" -> "DALL-E 3". Unknown
// ids are title-cased on their dash/underscore-separated words.
func FormatImageModelName(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return ""
	}
	if rest, ok := strings.CutPrefix(m, "dall-e"); ok {
		return strings.TrimSpace("DALL-E " + strings.Trim(rest, "-_ "))
	}
	words := strings.FieldsFunc(m, func(r rune) bool { return r == '-' || r == '_' || r == ' ' })
	for i, w := range words {
		switch w {
		case "gpt", "ai":
			words[i] = strings.ToUpper(w)
		default:
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

func orDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}

// providerDisplayName maps an ports.ImageProvider name to a human-friendly
// label for messages/captions (e.g. "wan25" -> "Wan 2.5"). The image provider
// label is the active image model formatted by FormatImageModelName (e.g.
// "gpt-image-2" -> "GPT Image 2"), and can be overridden via config.Config.DisplayImageProviderName
// (DISPLAY_IMAGE_PROVIDER_NAME) so the UI isn't hardcoded to a specific
// vendor/model name.
func (u *BotUseCase) providerDisplayName(provider string) string {
	switch provider {
	case ports.ImageProviderGemini:
		return "Nano Banana 2"
	case ports.ImageProviderDALLE:
		if u.imageProviderDisplayName != "" {
			return u.imageProviderDisplayName
		}
		return provider
	case ports.MediaProviderUserUpload:
		return "User Upload"
	case ports.VideoProviderWan25:
		return "Wan 2.5"
	case ports.VideoProviderXAI:
		return "xAI Imagine Video"
	default:
		return provider
	}
}

func (u *BotUseCase) availableImageProviders() []ports.ImageProvider {
	names := make([]string, 0, len(u.imageProviders))
	for name := range u.imageProviders {
		names = append(names, name)
	}
	sort.Strings(names)
	providers := make([]ports.ImageProvider, 0, len(names))
	for _, name := range names {
		providers = append(providers, u.imageProviders[name])
	}
	return providers
}

// defaultImageProvider returns the provider used by one-tap actions (the
// first by name, i.e. the configured default-billed one) so a button can be
// offered without forcing a model choice.
func (u *BotUseCase) defaultImageProvider() (ports.ImageProvider, bool) {
	providers := u.availableImageProviders()
	if len(providers) == 0 {
		return nil, false
	}
	return providers[0], true
}

func isModerationError(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	statusMatches := strings.Contains(text, "status 400") ||
		strings.Contains(text, "status 403") ||
		strings.Contains(text, "status 422")
	if !statusMatches {
		return false
	}
	return strings.Contains(text, "moderation") ||
		strings.Contains(text, "safety") ||
		strings.Contains(text, "policy") ||
		strings.Contains(text, "content filter") ||
		strings.Contains(text, "content_policy_violation") ||
		strings.Contains(text, "flagged by a content checker") ||
		strings.Contains(text, "content could not be processed")
}

func (u *BotUseCase) handleModerationGenerationError(ctx context.Context, chatID int64, lang i18n.Language, prompt string, cause error) error {
	if !isModerationError(cause) {
		return cause
	}
	explanation, err := u.llm.ExplainModeration(ctx, ports.ModerationExplanationRequest{
		SystemPrompt: "Analyze this prompt and explain what triggered the AI safety moderation filter. Reply briefly, friendly, and practical.",
		UserPrompt:   prompt,
		Lang:         string(lang),
	})
	if err != nil || strings.TrimSpace(explanation) == "" {
		return u.tg.SendMessage(chatID, i18n.T(lang, "generation.blocked_default"))
	}
	return u.tg.SendMessage(chatID, i18n.T(lang, "generation.blocked_with_reason", explanation))
}

func parseClientIDFromPayload(payload string, callbackData string) (int64, error) {
	id, err := strconv.ParseInt(payload, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse client id from callback data %q: %w", callbackData, err)
	}
	return id, nil
}

func scheduleLocation(state *scheduleWizardState) *time.Location {
	if state.loc == nil {
		return time.UTC
	}
	return state.loc
}
