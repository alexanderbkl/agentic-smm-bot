package application

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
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

var mainMenuButtons = []string{"New Client", "My Clients", "Support"}

const (
	// ButtonNewClient is the persistent reply-keyboard label that starts the
	// new client onboarding wizard.
	ButtonNewClient = "New Client"
	// ButtonMyClients is the persistent reply-keyboard label that lists the
	// requesting user's clients.
	ButtonMyClients = "My Clients"
)

type BotUseCase struct {
	tg       ports.TelegramSender
	health   ports.HealthRepository
	users    ports.UserRepository
	messages ports.UserMessageRepository
	clients  ports.ClientRepository

	wizardsMu sync.Mutex
	// wizards holds in-progress "New Client"/"Edit Client" conversations
	// keyed by chat ID. This state is intentionally ephemeral (in-memory
	// only): it is lost on process restart, at which point the user would
	// need to restart the wizard from the "New Client"/"Edit" button.
	wizards map[int64]*clientWizardState
}

func NewBotUseCase(tg ports.TelegramSender, health ports.HealthRepository, users ports.UserRepository, messages ports.UserMessageRepository, clients ports.ClientRepository) *BotUseCase {
	return &BotUseCase{
		tg:       tg,
		health:   health,
		users:    users,
		messages: messages,
		clients:  clients,
		wizards:  make(map[int64]*clientWizardState),
	}
}

// HandleStart implements the /start auth & onboarding flow: it looks up the
// Telegram user by telegram_id, creating one on first contact, then greets
// them with the persistent main menu keyboard. It is safe to call repeatedly.
func (u *BotUseCase) HandleStart(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	if err := u.health.Ping(ctx); err != nil {
		return u.tg.SendMessage(chatID, "Bot is running, but database is unreachable.")
	}

	user, isNew, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}

	greeting := fmt.Sprintf("Welcome back, %s!", user.FirstName)
	if isNew {
		greeting = fmt.Sprintf("Hello %s! Welcome to Agentic SMM Bot.", user.FirstName)
	}

	return u.tg.SendMessageWithKeyboard(chatID, greeting, mainMenuButtons)
}

func (u *BotUseCase) HandleMessageResponse(ctx context.Context, chatID int64, response string) error {
	return u.tg.SendMessage(chatID, response)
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
		TelegramID:   tgUser.TelegramID,
		Username:     tgUser.Username,
		FirstName:    tgUser.FirstName,
		LanguageCode: tgUser.LanguageCode,
		Status:       domain.UserStatusActive,
	}

	if err := u.users.Create(ctx, newUser); err != nil {
		return nil, false, fmt.Errorf("create user: %w", err)
	}

	return newUser, true, nil
}
