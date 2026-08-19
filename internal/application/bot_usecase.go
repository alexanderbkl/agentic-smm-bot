package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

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
	TelegramUser TelegramUser
	Data         string
}

// Menu button message keys (see internal/infrastructure/i18n). Buttons are
// rendered in the user's preferred language, so callers should match
// incoming reply-keyboard text against these keys with MatchesMenuButton
// rather than comparing literal strings.
const (
	MenuKeyNewClient  = "menu.new_client"
	MenuKeyMyClients  = "menu.my_clients"
	MenuKeyCreatePost = "menu.create_post"
	MenuKeySupport    = "menu.support"
	MenuKeyLanguage   = "menu.language"
)

var mainMenuKeys = []string{MenuKeyNewClient, MenuKeyMyClients, MenuKeyCreatePost, MenuKeySupport, MenuKeyLanguage}

// mainMenuButtons renders the persistent reply keyboard labels in lang.
func mainMenuButtons(lang i18n.Language) []string {
	buttons := make([]string, 0, len(mainMenuKeys))
	for _, key := range mainMenuKeys {
		buttons = append(buttons, i18n.T(lang, key))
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
	tg              ports.TelegramSender
	health          ports.HealthRepository
	users           ports.UserRepository
	messages        ports.UserMessageRepository
	clients         ports.ClientRepository
	llm             ports.LLMProvider
	postDrafts      ports.PostDraftRepository
	imageProviders  map[string]ports.ImageProvider
	generatedImages ports.GeneratedImageRepository
	imageStore      *imagestore.Store
	videoProviders  map[string]ports.VideoProvider
	generatedVideos ports.GeneratedVideoRepository
	videoStore      *imagestore.Store
	publisher       ports.SocialPublisher
	// objectStorage is optional: if nil, publishing falls back to failing
	// with a clear error rather than trying to hand Meta a local file
	// path it can't reach.
	objectStorage ports.ObjectStorage
	// jobs is optional: if nil, "Schedule Post" falls back to failing
	// with a clear error rather than silently doing nothing.
	jobs ports.JobEnqueuer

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

	scheduleWizardsMu sync.Mutex
	scheduleWizards   map[int64]*scheduleWizardState

	imageWizardsMu sync.Mutex
	// imageWizards holds in-progress "Generate from examples"/"Edit image"
	// conversations (collecting photos, then a prompt) keyed by chat ID.
	imageWizards map[int64]*imageWizardState

	standaloneVideoWizardsMu sync.Mutex
	standaloneVideoWizards   map[int64]*standaloneVideoWizardState

	imageToVideoWizardsMu sync.Mutex
	imageToVideoWizards   map[int64]*imageToVideoWizardState

	postMediaUploadWizardsMu sync.Mutex
	postMediaUploadWizards   map[int64]*postMediaUploadWizardState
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
	generatedImages ports.GeneratedImageRepository,
	imageStore *imagestore.Store,
	videoProviders map[string]ports.VideoProvider,
	generatedVideos ports.GeneratedVideoRepository,
	videoStore *imagestore.Store,
	publisher ports.SocialPublisher,
	objectStorage ports.ObjectStorage,
	jobs ports.JobEnqueuer,
) *BotUseCase {
	return &BotUseCase{
		tg:              tg,
		health:          health,
		users:           users,
		messages:        messages,
		clients:         clients,
		wizards:         make(map[int64]*clientWizardState),
		llm:             llm,
		postDrafts:      postDrafts,
		imageProviders:  imageProviders,
		generatedImages: generatedImages,
		imageStore:      imageStore,
		videoProviders:  videoProviders,
		generatedVideos: generatedVideos,
		videoStore:      videoStore,
		publisher:       publisher,
		objectStorage:   objectStorage,
		jobs:            jobs,
		postWizards:     make(map[int64]*postWizardState),
		postIdeas:       make(map[int64]*generatedPostIdeasState),

		instagramWizards:       make(map[int64]*instagramWizardState),
		scheduleWizards:        make(map[int64]*scheduleWizardState),
		imageWizards:           make(map[int64]*imageWizardState),
		standaloneVideoWizards: make(map[int64]*standaloneVideoWizardState),
		imageToVideoWizards:    make(map[int64]*imageToVideoWizardState),
		postMediaUploadWizards: make(map[int64]*postMediaUploadWizardState),
	}
}

// HandleStart implements the /start auth & onboarding flow: it looks up the
// Telegram user by telegram_id, creating one on first contact, then greets
// them with the persistent main menu keyboard. It is safe to call repeatedly.
func (u *BotUseCase) HandleStart(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	if err := u.health.Ping(ctx); err != nil {
		return u.tg.SendMessage(chatID, i18n.T(i18n.Default, "start.db_unreachable"))
	}

	user, isNew, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}

	lang := i18n.Normalize(user.PreferredLanguage)
	greeting := i18n.T(lang, "start.welcome_back", user.FirstName)
	if isNew {
		greeting = i18n.T(lang, "start.hello", user.FirstName)
	}

	return u.tg.SendMessageWithKeyboard(chatID, greeting, mainMenuButtons(lang))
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

	return u.tg.SendMessageWithKeyboard(chatID, i18n.T(lang, "start.welcome_back", user.FirstName), mainMenuButtons(lang))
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
	msg := i18n.T(lang, "message.no_valid_response", text)
	buttons := mainMenuButtons(lang)
	return u.tg.SendMessageWithKeyboard(chatID, msg, buttons)
}

func (u *BotUseCase) HandleIncomingMessage(ctx context.Context, message domain.UserMessage) error {
	if err := u.messages.Create(ctx, message); err != nil {
		return err
	}

	return nil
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

	return newUser, true, nil
}
