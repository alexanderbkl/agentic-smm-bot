package application

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/imagestore"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// TelegramUser carries the identity fields Telegram provides on every update.
type TelegramUser struct {
	TelegramID   int64
	Username     string
	FirstName    string
	LanguageCode string
}

// CallbackQuery carries the data needed to route an inline keyboard button
// tap back to a use case handler.
type CallbackQuery struct {
	ID           string
	ChatID       int64
	MessageID    int
	TelegramUser TelegramUser
	Data         string
}

// Menu button message keys (see internal/infrastructure/i18n). Buttons are
// rendered in the user's preferred language, so callers should match
// incoming reply-keyboard text against these keys with MatchesMenuButton
// rather than comparing literal strings.
const (
	MenuKeyNewClient   = "menu.new_client"
	MenuKeyMyClients   = "menu.my_clients"
	MenuKeyCreatePost  = "menu.create_post"
	MenuKeyVideoStudio = "menu.video_studio"
	MenuKeyAIConsole   = "menu.ai_console"
	MenuKeySupport     = "menu.support"
	MenuKeyLanguage    = "menu.language"
	MenuKeyWebLogin    = "menu.web_login"
	MenuKeyUsage       = "menu.usage"
	MenuKeyTimezone    = "menu.timezone"
	MenuKeyBuyCredit   = "menu.buy_credit"
	MenuKeyReferral    = "menu.referral"
	MenuKeyAdmin       = "menu.admin"
)

var mainMenuKeys = []string{MenuKeyNewClient, MenuKeyMyClients, MenuKeyCreatePost, MenuKeyVideoStudio, MenuKeySupport, MenuKeyLanguage, MenuKeyWebLogin, MenuKeyUsage, MenuKeyBuyCredit, MenuKeyReferral, MenuKeyTimezone}

// mainMenuButtons renders the persistent reply keyboard labels in lang.
func mainMenuButtons(lang i18n.Language) []string {
	buttons := make([]string, 0, len(mainMenuKeys))
	for _, key := range mainMenuKeys {
		buttons = append(buttons, i18n.T(lang, key))
	}
	return buttons
}

// menuButtonsFor renders the main menu for user, appending the admin button
// only when the user is an admin.
func (u *BotUseCase) menuButtonsFor(ctx context.Context, user *domain.User, tgUser TelegramUser, lang i18n.Language) []string {
	buttons := mainMenuButtons(lang)
	role := ""
	if u.accounts != nil {
		acct, err := u.accounts.Get(ctx, user.ID)
		if err != nil {
			return buttons
		}
		role = acct.Role
	}
	if isAdmin(u.adminIDs, tgUser.TelegramID, role) {
		buttons = append(buttons, i18n.T(lang, MenuKeyAdmin))
	}
	// The console is allow-listed separately from the admin role, so only
	// those users see the button at all.
	if u.aiConsole != nil && u.aiConsole.Allowed(tgUser.TelegramID) {
		buttons = append(buttons, i18n.T(lang, MenuKeyAIConsole))
	}
	return buttons
}

// MatchesMenuButton reports whether text matches the rendering of key in
// any supported language, so a button tap is recognized even if it was
// rendered before the user last switched language.
func MatchesMenuButton(text string, key string) bool {
	trimmed := strings.TrimSpace(text)
	for _, lang := range i18n.Supported {
		if strings.EqualFold(trimmed, i18n.T(lang, key)) {
			return true
		}
	}
	return false
}

type BotUseCase struct {
	tg       ports.TelegramSender
	health   ports.HealthRepository
	users    ports.UserRepository
	messages ports.UserMessageRepository
	clients  ports.ClientRepository
	llm      ports.LLMProvider
	// llmProviders holds the user-selectable text LLMs keyed by provider
	// name (see SetLLMProviders); when it has fewer than 2 entries the
	// create-post wizard skips the provider choice and uses llm.
	llmProviders    map[string]ports.LLMProvider
	postDrafts      ports.PostDraftRepository
	imageProviders  map[string]ports.ImageProvider
	generatedImages ports.GeneratedImageRepository
	imageStore      *imagestore.Store
	// imageProviderDisplayName overrides the human-friendly label used for
	// ports.ImageProviderDALLE in UI text/buttons (see providerDisplayName),
	// set from config.Config.DisplayImageProviderName
	// (DISPLAY_IMAGE_PROVIDER_NAME). Empty means use the built-in default.
	imageProviderDisplayName string
	videoProviders           map[string]ports.VideoProvider
	generatedVideos          ports.GeneratedVideoRepository
	videoStore               *imagestore.Store
	// publishers holds every configured ports.SocialPublisher, keyed by
	// ports.PublisherInstagram/ports.PublisherTikTok, so "Publish to
	// Instagram"/"Publish to TikTok" can each select the right adapter.
	// A missing/nil entry means that platform hasn't been configured.
	publishers map[string]ports.SocialPublisher
	// objectStorage is optional: if nil, publishing falls back to failing
	// with a clear error rather than trying to hand Meta a local file
	// path it can't reach.
	objectStorage ports.ObjectStorage
	// jobs is optional: if nil, "Schedule Post" falls back to failing
	// with a clear error rather than silently doing nothing.
	jobs ports.JobEnqueuer
	// video is optional: nil disables the Video Studio menu/upload flow.
	video *VideoStudio
	// aiConsole is optional: nil hides the "Talk to AI" entry point.
	aiConsole *AIConsole
	// aiActive marks chats currently in console mode, so plain text is
	// routed to the agent instead of the normal handlers.
	aiActive sync.Map
	// videoUploadAwaiting marks chats where the next video/document upload
	// belongs to the Video Studio; the value is the chosen
	// domain.VideoShortsOptions.
	videoUploadAwaiting sync.Map
	// videoWatchers deduplicates the background status polls started for an
	// uploaded project (keyed by project ID).
	videoWatchers sync.Map
	// usage is optional: if nil, text generation costs are not added to
	// the per-user usage ledger (see SetUsageRepository).
	usage ports.UsageRepository
	// accounts is optional: if nil, credit is not enforced and balances
	// are not shown (see SetAccounts).
	accounts ports.AccountRepository
	adminIDs map[int64]bool

	support ports.SupportRepository
	// withdrawals is optional: nil disables cash withdrawals and redemption.
	withdrawals    ports.WithdrawalRepository
	withdrawStates sync.Map
	// pricing is optional: nil disables the admin markup editor.
	pricing ports.PricingRepository
	// referrals is optional: nil disables referrals and the signup bonus.
	referrals   ports.ReferralRepository
	botUsername string
	// plans holds the in-progress content plan per chat (*contentPlanState).
	plans sync.Map
	// supportAwaiting marks chats where the next text is a support petition.
	supportAwaiting sync.Map

	// buyAwaiting marks chats where the next text is a custom top-up amount.
	buyAwaiting sync.Map

	adminMu     sync.Mutex
	adminStates map[int64]*adminState

	wizardsMu sync.Mutex
	// wizards holds in-progress "New Client"/"Edit Client" conversations
	// keyed by chat ID. This state is intentionally ephemeral (in-memory
	// only): it is lost on process restart, at which point the user would
	// need to restart the wizard from the "New Client"/"Edit" button.
	wizards map[int64]*clientWizardState

	postWizardsMu sync.Mutex
	postWizards   map[int64]*postWizardState

	postIdeasMu sync.Mutex
	postIdeas   map[int64]*generatedPostIdeasState

	instagramWizardsMu sync.Mutex
	instagramWizards   map[int64]*instagramWizardState

	tiktokWizardsMu sync.Mutex
	tiktokWizards   map[int64]*tiktokWizardState

	scheduleWizardsMu sync.Mutex
	scheduleWizards   map[int64]*scheduleWizardState

	imageWizardsMu sync.Mutex
	// imageWizards holds in-progress "Generate from examples"/"Edit image"
	// conversations (collecting photos, then a prompt) keyed by chat ID.
	imageWizards map[int64]*imageWizardState

	standaloneImageWizardsMu sync.Mutex
	// standaloneImageWizards holds in-progress "Generate Image" (detached,
	// text-prompt-only, not tied to a post draft) conversations keyed by
	// chat ID.
	standaloneImageWizards map[int64]*standaloneImageWizardState

	standaloneVideoWizardsMu sync.Mutex
	standaloneVideoWizards   map[int64]*standaloneVideoWizardState

	imageToVideoWizardsMu sync.Mutex
	imageToVideoWizards   map[int64]*imageToVideoWizardState

	postMediaUploadWizardsMu sync.Mutex
	postMediaUploadWizards   map[int64]*postMediaUploadWizardState

	editPostWizardsMu sync.Mutex
	// editPostWizards holds in-progress "Edit post" text/media changes on
	// saved post drafts, keyed by chat.
	editPostWizards map[int64]*editPostWizardState

	modifyPostVariationWizardsMu sync.Mutex
	// modifyPostVariationWizards holds in-progress "✏️ Modify with
	// instructions" conversations (collecting free-text edit instructions
	// for a single cached post variation) keyed by chat ID.
	modifyPostVariationWizards map[int64]*modifyPostVariationWizardState

	// syncAsyncMediaGeneration forces runAsync to execute synchronously
	// instead of spawning a goroutine. It exists purely so unit tests can
	// assert on the outcome of image/video generation without needing to
	// poll/sleep for a background goroutine to finish; production code
	// always leaves this false so the Telegram long-poll loop is never
	// blocked on ports.ImageProvider/ports.VideoProvider calls (see
	// runAsync).
	syncAsyncMediaGeneration bool

	// loginTokens issues the one-time tokens used by HandleWebLoginButton
	// to bridge a Telegram user to an authenticated Web UI session (see
	// application.WebUseCase.ExchangeLoginToken). Optional: if nil, the
	// web login button replies that the feature isn't configured.
	loginTokens ports.LoginTokenRepository
	// webUIBaseURL is the origin the one-time login link is built against,
	// e.g. "https://app.example.com" (WEB_UI_BASE_URL). Optional: if
	// empty, the web login button replies that the feature isn't
	// configured.
	webUIBaseURL string

	// tiktokLinker, when enabled, lets "Connect TikTok" send the user a
	// TikTok OAuth authorization link instead of asking for raw
	// credentials (see SetTikTokOAuth).
	tiktokLinker TikTokAuthLinker
	// linkedinLinker, when enabled, lets "Connect LinkedIn" send the user a
	// LinkedIn OAuth authorization link (see SetLinkedInOAuth).
	linkedinLinker LinkedInAuthLinker
	// contactEmail/contactTelegram tell users how to reach the developer
	// (see SetContact).
	contactEmail    string
	contactTelegram string

	// creativeState backs the Newsjack / Roast / One-Click Month flows
	// (see creative_wizards.go).
	creativeState
}

// TikTokAuthLinker builds TikTok OAuth authorization links; implemented by
// tiktokoauth.Service.
type TikTokAuthLinker interface {
	Enabled() bool
	LinkFor(clientID, chatID int64, lang string) string
}

// LinkedInAuthLinker builds LinkedIn OAuth authorization links; implemented
// by linkedinoauth.Service.
type LinkedInAuthLinker interface {
	Enabled() bool
	LinkFor(clientID, chatID int64, lang string) string
}

// runAsync runs fn on a new goroutine, unless syncAsyncMediaGeneration is
// set (test-only), in which case it runs fn synchronously. It is used to
// wrap every long-running ports.ImageProvider.GenerateImage/EditImage and
// ports.VideoProvider.GenerateVideo call so the Telegram handler that
// triggered it can return immediately (its own "⏳ Generating..." message
// already sent) and the long-polling cycle completes, keeping the bot
// responsive to other commands while media generates in the background.
// The result/error is later pushed to the chat via u.tg from inside fn.
func (u *BotUseCase) runAsync(fn func()) {
	if u.syncAsyncMediaGeneration {
		fn()
		return
	}
	go fn()
}

func NewBotUseCase(
	tg ports.TelegramSender,
	health ports.HealthRepository,
	users ports.UserRepository,
	messages ports.UserMessageRepository,
	clients ports.ClientRepository,
	llm ports.LLMProvider,
	postDrafts ports.PostDraftRepository,
	imageProviders map[string]ports.ImageProvider,
	imageProviderDisplayName string,
	generatedImages ports.GeneratedImageRepository,
	imageStore *imagestore.Store,
	videoProviders map[string]ports.VideoProvider,
	generatedVideos ports.GeneratedVideoRepository,
	videoStore *imagestore.Store,
	publishers map[string]ports.SocialPublisher,
	objectStorage ports.ObjectStorage,
	jobs ports.JobEnqueuer,
	loginTokens ports.LoginTokenRepository,
	webUIBaseURL string,
) *BotUseCase {
	return &BotUseCase{
		tg:                       tg,
		health:                   health,
		users:                    users,
		messages:                 messages,
		clients:                  clients,
		wizards:                  make(map[int64]*clientWizardState),
		llm:                      llm,
		postDrafts:               postDrafts,
		imageProviders:           imageProviders,
		imageProviderDisplayName: imageProviderDisplayName,
		generatedImages:          generatedImages,
		imageStore:               imageStore,
		videoProviders:           videoProviders,
		generatedVideos:          generatedVideos,
		videoStore:               videoStore,
		publishers:               publishers,
		objectStorage:            objectStorage,
		jobs:                     jobs,
		loginTokens:              loginTokens,
		webUIBaseURL:             webUIBaseURL,
		postWizards:              make(map[int64]*postWizardState),
		postIdeas:                make(map[int64]*generatedPostIdeasState),

		instagramWizards:       make(map[int64]*instagramWizardState),
		tiktokWizards:          make(map[int64]*tiktokWizardState),
		scheduleWizards:        make(map[int64]*scheduleWizardState),
		adminStates:            make(map[int64]*adminState),
		imageWizards:           make(map[int64]*imageWizardState),
		standaloneImageWizards: make(map[int64]*standaloneImageWizardState),
		standaloneVideoWizards: make(map[int64]*standaloneVideoWizardState),
		imageToVideoWizards:    make(map[int64]*imageToVideoWizardState),
		postMediaUploadWizards: make(map[int64]*postMediaUploadWizardState),

		editPostWizards:            make(map[int64]*editPostWizardState),
		modifyPostVariationWizards: make(map[int64]*modifyPostVariationWizardState),
	}
}

// HandleStart implements the /start auth & onboarding flow: it looks up the
// Telegram user by telegram_id, creating one on first contact, then greets
// them with the persistent main menu keyboard. It is safe to call repeatedly.
func (u *BotUseCase) HandleStart(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	if err := u.health.Ping(ctx); err != nil {
		return u.tg.SendMessage(chatID, i18n.T(i18n.Default, "start.db_unreachable"))
	}

	user, isNew, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}

	if isNew {
		u.attachReferrer(ctx, user.ID, payload)
		if source := sanitizeAcquisitionSource(payload); source != "" {
			if err := u.users.SetAcquisitionSource(ctx, user.ID, source); err != nil {
				log.Printf("record acquisition source for user %d: %v", user.ID, err)
			}
		}
		logAcquisition(user.ID, payload)
	}

	lang := i18n.Normalize(user.PreferredLanguage)
	greeting := i18n.T(lang, "start.welcome_back", user.FirstName)
	if isNew {
		greeting = i18n.T(lang, "start.hello", user.FirstName)
	}

	if err := u.tg.SendMessageWithKeyboard(chatID, greeting, u.menuButtonsFor(ctx, user, tgUser, lang)); err != nil {
		return err
	}
	// First contact: one concrete next step beats an eleven-button menu with no
	// context. Without a client the bot cannot generate anything, so this is
	// where first-run conversion is won or lost.
	if isNew && strings.TrimSpace(payload) != StartPayloadBuyCredits {
		u.sendFirstRunOnboarding(ctx, chatID, user.ID, lang)
	}
	// The web UI's "Buy credits" button deep-links here (t.me/<bot>?start=buy_credits).
	if strings.TrimSpace(payload) == StartPayloadBuyCredits {
		return u.sendBuyOptions(chatID, lang)
	}
	// A returning user who already created a brand but never generated
	// anything gets one concrete action instead of a menu: this cohort is
	// the cheapest conversion available, and 0 of 18 announcement signups
	// came back on their own.
	if !isNew {
		u.sendUnfinishedOnboardingNudge(ctx, chatID, user, lang)
	}
	return nil
}

// StartPayloadBuyCredits is the /start deep-link payload that opens the
// Telegram Stars top-up menu.
const StartPayloadBuyCredits = "buy_credits"

// logAcquisition records the /start payload of a brand-new user so marketing
// channels can be told apart after the Telegram hop. A landing page forwards
// its utm_source as "lp_<source>"; referrals use "ref_<code>" and are handled
// separately. Everything else is reduced to a safe token and capped, because
// the payload is attacker-controlled text.
func logAcquisition(userID int64, payload string) {
	if source := sanitizeAcquisitionSource(payload); source != "" {
		log.Printf("acquisition user=%d payload=%q", userID, source)
	}
}

// sanitizeAcquisitionSource turns an attacker-controlled /start payload into
// a short, safe attribution token (letters, digits, underscore, dash), or ""
// when the payload carries no channel information. Referral and buy-credit
// payloads are skipped: the first is already recorded on the user row, the
// second is an action, not a channel, and would otherwise pollute the
// per-channel funnel with a fake "buy_credits" source.
func sanitizeAcquisitionSource(payload string) string {
	payload = strings.TrimSpace(payload)
	if payload == "" || payload == StartPayloadBuyCredits ||
		strings.HasPrefix(payload, domain.ReferralStartPrefix) {
		return ""
	}
	const maxLen = 48
	var b strings.Builder
	for _, r := range payload {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
			if b.Len() >= maxLen {
				break
			}
		}
	}
	return b.String()
}

// sendFirstRunOnboarding gives a brand-new user a single, explicit next step.
// New users get the $1 bonus but most never create a client, and without a
// client nothing can be generated — so onboarding is the real conversion gate.
func (u *BotUseCase) sendFirstRunOnboarding(ctx context.Context, chatID, userID int64, lang i18n.Language) {
	clients, err := u.clients.ListByUserID(ctx, userID)
	if err != nil || len(clients) > 0 {
		return
	}
	row := []ports.InlineButton{{
		Text:         i18n.T(lang, "onboarding.first_run_button"),
		CallbackData: cbNewClient,
	}}
	// Best effort: a failed onboarding message must not break /start.
	_ = u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "onboarding.first_run"), [][]ports.InlineButton{row})
}

// sendUnfinishedOnboardingNudge is the returning-user half of first-run
// onboarding: someone who comes back after a break with a brand but no posts
// gets one tap that resumes the job they left unfinished. Best-effort, since
// a failed nudge must never break /start.
func (u *BotUseCase) sendUnfinishedOnboardingNudge(ctx context.Context, chatID int64, user *domain.User, lang i18n.Language) {
	// LastSeenAt is the value loaded before getOrCreateUser touched the row.
	if time.Since(user.LastSeenAt) < 6*time.Hour {
		return
	}

	clients, err := u.clients.ListByUserID(ctx, user.ID)
	if err != nil {
		return
	}
	if len(clients) == 0 {
		row := []ports.InlineButton{{
			Text:         i18n.T(lang, "onboarding.first_run_button"),
			CallbackData: cbNewClient,
		}}
		_ = u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "onboarding.returning_no_brand"), [][]ports.InlineButton{row})
		return
	}
	if len(clients) != 1 {
		return
	}
	drafts, err := u.postDrafts.ListByClientID(ctx, clients[0].ID)
	if err != nil || len(drafts) > 0 {
		return
	}
	row := []ports.InlineButton{{
		Text:         i18n.T(lang, "onboarding.first_posts"),
		CallbackData: fmt.Sprintf("%s:%d", cbClientGenerate, clients[0].ID),
	}}
	_ = u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "onboarding.unfinished_brand", clients[0].Name), [][]ports.InlineButton{row})
}

// HandleLanguageButton shows the language picker inline keyboard, letting
// the user switch their stored preferred language at any time.
func (u *BotUseCase) HandleLanguageButton(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}

	lang := i18n.Normalize(user.PreferredLanguage)
	rows := make([][]ports.InlineButton, 0, len(i18n.Supported))
	for _, l := range i18n.Supported {
		rows = append(rows, []ports.InlineButton{
			{Text: i18n.DisplayName(l), CallbackData: fmt.Sprintf("%s:%s", cbSetLanguage, l)},
		})
	}

	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "language.choose"), rows)
}

// setLanguage persists the user's chosen language and confirms the change,
// re-sending the main menu keyboard translated into the new language.
func (u *BotUseCase) setLanguage(ctx context.Context, chatID int64, tgUser TelegramUser, code string) error {
	lang := i18n.Normalize(code)

	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}

	if err := u.users.UpdateLanguage(ctx, user.ID, string(lang)); err != nil {
		return fmt.Errorf("update user language: %w", err)
	}

	if err := u.tg.SendMessage(chatID, i18n.T(lang, "language.updated", i18n.DisplayName(lang))); err != nil {
		return err
	}

	return u.tg.SendMessageWithKeyboard(chatID, i18n.T(lang, "start.welcome_back", user.FirstName), u.menuButtonsFor(ctx, user, tgUser, lang))
}

func (u *BotUseCase) HandleMessageResponse(ctx context.Context, chatID int64, response string) error {
	return u.tg.SendMessage(chatID, response)
}

// HandleUnrecognizedText replies to free-text input that didn't match any
// known command, button, or in-progress wizard, in the user's preferred
// language. The response includes the main menu keyboard to guide the user
// back to navigation.
func (u *BotUseCase) HandleUnrecognizedText(ctx context.Context, chatID int64, tgUser TelegramUser, text string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}

	lang := i18n.Normalize(user.PreferredLanguage)

	// A bare number outside any wizard is a request for that many posts. The
	// 2026-12-04 churn replay showed the whole failure mode: a user created a
	// brand, received three variations, typed "25", and was answered
	// "Не удалось получить корректный ответ на: 25" — the last message he ever
	// received, with 87% of his credit unspent. Numbers are the one input a
	// new user reliably tries, so they get the thing they asked for.
	if count, ok := parseBatchPostCount(text); ok {
		handled, err := u.implicitBatchPosts(ctx, chatID, user, lang, count)
		if handled || err != nil {
			return err
		}
	}

	msg := i18n.T(lang, "message.didnt_understand")
	rows := [][]ports.InlineButton{{
		{Text: i18n.T(lang, "button.create_post"), CallbackData: cbClientList},
		{Text: i18n.T(lang, "onboarding.first_run_button"), CallbackData: cbNewClient},
	}}
	return u.tg.SendMessageWithInlineKeyboard(chatID, msg, rows)
}

// implicitBatchPosts turns a bare number typed outside the post wizard into an
// offer to generate that many posts for the user's most recent brand. It asks
// for one confirmation tap rather than spending credit on a guess — "25" is
// ambiguous, and a batch costs a visible slice of the $1 signup credit — but it
// always replies, which is the part the old bot got wrong.
//
// Returns handled=false when the user has no brand to generate for, so the
// caller can fall back to its own reply.
func (u *BotUseCase) implicitBatchPosts(ctx context.Context, chatID int64, user *domain.User, lang i18n.Language, count int) (bool, error) {
	clients, err := u.clients.ListByUserID(ctx, user.ID)
	if err != nil || len(clients) == 0 {
		return false, nil
	}
	client := clients[0] // ListByUserID is newest-first
	estimate := estimateTextCostUSD("") * float64(batchCalls(count))
	msg := i18n.T(lang, "create_post.batch_confirm", count, client.Name, formatCostUSD(estimate))
	rows := [][]ports.InlineButton{
		{
			{Text: i18n.T(lang, "button.generate_posts", count), CallbackData: fmt.Sprintf("%s:%d:%d", cbBatchConfirm, count, client.ID)},
		},
		{
			{Text: i18n.T(lang, "button.create_post"), CallbackData: fmt.Sprintf("%s:%d", cbClientGenerate, client.ID)},
		},
	}
	return true, u.tg.SendMessageWithInlineKeyboard(chatID, msg, rows)
}

// confirmBatchPosts runs the batch a cbBatchConfirm tap asked for.
func (u *BotUseCase) confirmBatchPosts(ctx context.Context, chatID int64, tgUser TelegramUser, count int, clientID int64) error {
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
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
	return u.startBatchPosts(ctx, chatID, state, count)
}

func (u *BotUseCase) HandleIncomingMessage(ctx context.Context, message domain.UserMessage) error {
	if err := u.messages.Create(ctx, message); err != nil {
		return err
	}

	return nil
}

// HandleWebLoginButton mints a one-time login token (application.
// GenerateOpaqueToken, persisted via ports.LoginTokenRepository) and
// replies with a Web UI login link built from webUIBaseURL, letting the
// user authenticate the web frontend as themselves without a password
// (see application.WebUseCase.ExchangeLoginToken, which redeems it).
func (u *BotUseCase) HandleWebLoginButton(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	if u.loginTokens == nil || u.webUIBaseURL == "" {
		log.Printf("weblogin: not configured (user_id=%d, token_repo_set=%t, WEB_UI_BASE_URL_set=%t): set WEB_UI_BASE_URL in the bot process environment (e.g. systemd unit) and restart it", user.ID, u.loginTokens != nil, u.webUIBaseURL != "")
		return u.tg.SendMessage(chatID, i18n.T(lang, "weblogin.not_configured"))
	}

	tokenStr, err := GenerateOpaqueToken()
	if err != nil {
		return fmt.Errorf("generate login token: %w", err)
	}

	token := &domain.LoginToken{
		Token:     tokenStr,
		UserID:    user.ID,
		ExpiresAt: time.Now().Add(domain.LoginTokenValidity),
	}
	if err := u.loginTokens.Create(ctx, token); err != nil {
		log.Printf("weblogin: failed to persist login token (user_id=%d): %v", user.ID, err)
		return fmt.Errorf("create login token: %w", err)
	}

	log.Printf("weblogin: issued token (user_id=%d, expires_at=%s, base_url=%s)", user.ID, token.ExpiresAt.Format(time.RFC3339), u.webUIBaseURL)
	link := fmt.Sprintf("%s/login?token=%s", strings.TrimRight(u.webUIBaseURL, "/"), tokenStr)
	return u.tg.SendMessage(chatID, i18n.T(lang, "weblogin.link", link))
}

func (u *BotUseCase) getOrCreateUser(ctx context.Context, tgUser TelegramUser) (*domain.User, bool, error) {
	existing, err := u.users.FindByTelegramID(ctx, tgUser.TelegramID)
	if err == nil {
		if err := u.users.UpdateLastSeen(ctx, existing.ID); err != nil {
			return nil, false, fmt.Errorf("update last seen: %w", err)
		}
		return existing, false, nil
	}

	if !errors.Is(err, domain.ErrUserNotFound) {
		return nil, false, fmt.Errorf("find user by telegram id: %w", err)
	}

	newUser := &domain.User{
		TelegramID:        tgUser.TelegramID,
		Username:          tgUser.Username,
		FirstName:         tgUser.FirstName,
		LanguageCode:      tgUser.LanguageCode,
		PreferredLanguage: string(i18n.Normalize(tgUser.LanguageCode)),
		Status:            domain.UserStatusActive,
	}

	if err := u.users.Create(ctx, newUser); err != nil {
		return nil, false, fmt.Errorf("create user: %w", err)
	}

	u.grantSignupBonus(ctx, newUser.ID)
	return newUser, true, nil
}

// SetVideoStudio enables the Telegram Video Studio flow.
func (u *BotUseCase) SetVideoStudio(studio *VideoStudio) {
	u.video = studio
}

// SetLLMProviders registers the user-selectable text LLM providers used by
// the /create_post provider-selection step.
func (u *BotUseCase) SetLLMProviders(providers map[string]ports.LLMProvider) {
	u.llmProviders = providers
}

// llmByName returns the provider registered under name, falling back to
// the default configured LLM.
func (u *BotUseCase) llmByName(name string) ports.LLMProvider {
	if p, ok := u.llmProviders[name]; ok && p != nil {
		return p
	}
	return u.llm
}

// SetUsageRepository enables recording text generation costs in the
// per-user usage ledger (media costs are recorded by their repositories).
// SetSupportRepository enables the Support button and the admin inbox.
func (u *BotUseCase) SetSupportRepository(support ports.SupportRepository) {
	u.support = support
}

// SetTikTokOAuth enables the OAuth-based "Connect TikTok" flow.
func (u *BotUseCase) SetTikTokOAuth(l TikTokAuthLinker) {
	u.tiktokLinker = l
}

// SetLinkedInOAuth enables the OAuth-based "Connect LinkedIn" flow.
func (u *BotUseCase) SetLinkedInOAuth(l LinkedInAuthLinker) {
	u.linkedinLinker = l
}

// SetContact configures the developer contact details shown in the
// Instagram/TikTok connection guides.
func (u *BotUseCase) SetContact(email, telegram string) {
	u.contactEmail = strings.TrimSpace(email)
	u.contactTelegram = strings.TrimPrefix(strings.TrimSpace(telegram), "@")
}

func (u *BotUseCase) SetUsageRepository(usage ports.UsageRepository) {
	u.usage = usage
}

func (u *BotUseCase) recordTextUsage(ctx context.Context, userID int64, provider string, cost *float64) {
	recordTextUsage(ctx, u.usage, userID, provider, cost)
}
