package application

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// Callback payloads for the console. Approve/reject carry the action id.
const (
	cbAIConsole      = "ai"
	cbAIConsoleYes   = "ai:approve"
	cbAIConsoleNo    = "ai:reject"
	cbAIConsoleExit  = "ai:exit"
	cbAIConsoleReset = "ai:reset"
)

// SetAIConsole enables the "Talk to AI" console.
func (u *BotUseCase) SetAIConsole(console *AIConsole) {
	u.aiConsole = console
}

// aiChatLocks serialises console turns per chat. The Telegram update loop is
// single-threaded, but console turns run in a goroutine so they do not block
// other users' messages; without this, two quick messages could interleave.
var aiChatLocks sync.Map

func aiChatLock(chatID int64) *sync.Mutex {
	lock, _ := aiChatLocks.LoadOrStore(chatID, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

// aiSessionActive reports whether the chat is currently in console mode.
func (u *BotUseCase) aiSessionActive(chatID int64) bool {
	_, ok := u.aiActive.Load(chatID)
	return ok
}

func (u *BotUseCase) setAISessionActive(chatID int64, active bool) {
	if active {
		u.aiActive.Store(chatID, true)
		return
	}
	u.aiActive.Delete(chatID)
}

// aiAuthorized resolves the sender and checks the console allowlist. The
// allowlist is separate from the admin role on purpose: admin means "can
// manage users and credit", not "can run commands on this machine".
func (u *BotUseCase) aiAuthorized(ctx context.Context, tgUser TelegramUser) (*domain.User, bool, error) {
	if u.aiConsole == nil || !u.aiConsole.Enabled() {
		return nil, false, nil
	}
	if !u.aiConsole.Allowed(tgUser.TelegramID) {
		return nil, false, nil
	}
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return nil, false, err
	}
	return user, true, nil
}

// HandleAIConsoleButton enters console mode and greets the owner.
func (u *BotUseCase) HandleAIConsoleButton(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return err
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	if u.aiConsole == nil || !u.aiConsole.Enabled() {
		return u.tg.SendMessage(chatID, i18n.T(lang, "ai.unavailable"))
	}
	if !u.aiConsole.Allowed(tgUser.TelegramID) {
		// No hint that the feature exists for anyone else.
		return u.tg.SendMessage(chatID, i18n.T(lang, "ai.unavailable"))
	}

	if _, err := u.aiConsole.EnsureSession(ctx, user, chatID); err != nil {
		return err
	}
	u.setAISessionActive(chatID, true)

	rows := [][]ports.InlineButton{
		{{Text: i18n.T(lang, "ai.reset"), CallbackData: cbAIConsoleReset}},
		{{Text: i18n.T(lang, "ai.exit"), CallbackData: cbAIConsoleExit}},
	}
	return u.tg.SendMessageWithInlineKeyboard(
		chatID,
		i18n.T(lang, "ai.welcome", u.aiConsole.Model()),
		rows,
	)
}

// HandleAIConsoleText consumes a message while the chat is in console mode.
// It returns handled=false when the chat is not in console mode, so the
// caller can fall through to the normal handlers.
func (u *BotUseCase) HandleAIConsoleText(ctx context.Context, chatID int64, tgUser TelegramUser, text string) (bool, error) {
	if !u.aiSessionActive(chatID) {
		return false, nil
	}
	trimmed := strings.TrimSpace(text)
	if strings.EqualFold(trimmed, "/exit") {
		u.setAISessionActive(chatID, false)
		user, _, err := u.getOrCreateUser(ctx, tgUser)
		if err != nil {
			return true, err
		}
		return true, u.tg.SendMessage(chatID, i18n.T(i18n.Normalize(user.PreferredLanguage), "ai.exited"))
	}
	if strings.EqualFold(trimmed, "/reset") {
		user, ok, err := u.aiAuthorized(ctx, tgUser)
		if err != nil || !ok {
			return true, err
		}
		if err := u.aiConsole.ResetSession(ctx, user); err != nil {
			return true, err
		}
		return true, u.tg.SendMessage(chatID, i18n.T(i18n.Normalize(user.PreferredLanguage), "ai.reset_done"))
	}
	if trimmed == "" {
		return true, nil
	}

	user, ok, err := u.aiAuthorized(ctx, tgUser)
	if err != nil || !ok {
		return true, err
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	// Answer immediately so the owner knows the message landed, then run the
	// turn in the background: an agent turn can take a minute and the update
	// loop must keep serving everyone else.
	if err := u.tg.SendMessage(chatID, i18n.T(lang, "ai.thinking")); err != nil {
		return true, err
	}

	go func() {
		lock := aiChatLock(chatID)
		lock.Lock()
		defer lock.Unlock()

		runCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err := u.runAIConsoleTurn(runCtx, chatID, user, lang, trimmed); err != nil {
			log.Printf("ai console turn failed for chat %d: %v", chatID, err)
			_ = u.tg.SendMessage(chatID, i18n.T(lang, "ai.error"))
		}
	}()
	return true, nil
}

// runAIConsoleTurn executes one turn and delivers the reply.
func (u *BotUseCase) runAIConsoleTurn(ctx context.Context, chatID int64, user *domain.User, lang i18n.Language, text string) error {
	reply, err := u.aiConsole.Ask(ctx, user, chatID, text)
	if err != nil {
		return err
	}
	return u.deliverAIReply(ctx, chatID, lang, reply)
}

// deliverAIReply sends the text and, when the agent proposed a mutating
// action, the approve/reject keyboard.
func (u *BotUseCase) deliverAIReply(ctx context.Context, chatID int64, lang i18n.Language, reply *AIReply) error {
	if reply == nil {
		return nil
	}
	if reply.PendingActionID == 0 {
		return u.tg.SendMessage(chatID, reply.Text)
	}
	rows := [][]ports.InlineButton{
		{
			{Text: i18n.T(lang, "ai.approve"), CallbackData: fmt.Sprintf("%s:%d", cbAIConsoleYes, reply.PendingActionID)},
			{Text: i18n.T(lang, "ai.reject"), CallbackData: fmt.Sprintf("%s:%d", cbAIConsoleNo, reply.PendingActionID)},
		},
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, reply.Text, rows)
}

// HandleAIConsoleCallback handles approve, reject, reset and exit taps.
func (u *BotUseCase) HandleAIConsoleCallback(ctx context.Context, chatID int64, tgUser TelegramUser, data string) error {
	user, ok, err := u.aiAuthorized(ctx, tgUser)
	if err != nil || !ok {
		return err
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	action, arg, _ := strings.Cut(data, ":")
	if action != "ai" {
		return nil
	}
	switch arg {
	case "exit":
		u.setAISessionActive(chatID, false)
		return u.tg.SendMessage(chatID, i18n.T(lang, "ai.exited"))
	case "reset":
		if err := u.aiConsole.ResetSession(ctx, user); err != nil {
			return err
		}
		return u.tg.SendMessage(chatID, i18n.T(lang, "ai.reset_done"))
	case "approve", "reject":
		return nil // handled below with an id
	}

	// "<verb>:<actionID>"
	verb, idRaw, hasID := strings.Cut(arg, ":")
	if !hasID {
		// Older payload shape: "ai:approve" without an id. Nothing to do.
		return nil
	}
	var actionID int64
	if _, err := fmt.Sscanf(idRaw, "%d", &actionID); err != nil {
		return nil
	}

	go func() {
		lock := aiChatLock(chatID)
		lock.Lock()
		defer lock.Unlock()

		runCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		var reply *AIReply
		var applied bool
		var err error
		if verb == "approve" {
			reply, applied, err = u.aiConsole.Approve(runCtx, user, actionID)
		} else {
			reply, applied, err = u.aiConsole.Reject(runCtx, user, actionID)
		}
		if err != nil {
			log.Printf("ai console decision failed for chat %d: %v", chatID, err)
			_ = u.tg.SendMessage(chatID, i18n.T(lang, "ai.error"))
			return
		}
		if !applied {
			_ = u.tg.SendMessage(chatID, i18n.T(lang, "ai.already_decided"))
			return
		}
		if err := u.deliverAIReply(runCtx, chatID, lang, reply); err != nil {
			log.Printf("ai console reply failed for chat %d: %v", chatID, err)
		}
	}()
	return nil
}
