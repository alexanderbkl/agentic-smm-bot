---
name: telegram-command
description: "Add or change a Telegram bot entry point: slash command, reply-keyboard menu button, inline callback action, or wizard text/photo/video step. Covers cmd/bot dispatch, application.BotUseCase handlers, MenuKey constants, i18n keys in all four languages, ENDPOINTS.md and ROADMAP.md. Use when adding a /command, menu button, callback_data action or user-facing bot message."
---

# Add or change a Telegram entry point

Dispatch lives in `cmd/bot/main.go`; behaviour lives in `internal/application`; every string is
translated in `internal/infrastructure/i18n`.

## Checklist

- [ ] 1. Menu key (if it is a persistent button)
- [ ] 2. Dispatch case in `cmd/bot/main.go`
- [ ] 3. `BotUseCase` handler
- [ ] 4. Translations for en/es/ru/de
- [ ] 5. Wizard input wired (text/photo/video)
- [ ] 6. `ENDPOINTS.md` (+ `ROADMAP.md`)
- [ ] 7. Validation green

## 1. Menu key

In `internal/application/bot_usecase.go`:

```go
const MenuKeyHelp = "menu.help"
```

Append it to `mainMenuKeys` only if it belongs in the persistent reply keyboard, and add it to the
keyboard builder. `MatchesMenuButton(text, key)` compares the raw message against the translated
label in every supported language, so the key must exist in all four translation tables.

## 2. Dispatch

In `cmd/bot/main.go`, inside the text switch:

```go
case strings.EqualFold(text, "/help"), application.MatchesMenuButton(text, application.MenuKeyHelp):
    if err := useCase.HandleHelp(context.Background(), update.Message.Chat.ID, toTelegramUser(from)); err != nil {
        log.Printf("help: %v", err)
    }
```

Always accept both the slash command and the menu label. Inline buttons go through
`useCase.HandleCallbackQuery`; add the new `callback_data` case there.

## 3. Handler

Implement `func (u *BotUseCase) HandleHelp(...) error` in `internal/application` (or
`client_usecase.go` for client flows). Send through the `ports.TelegramSender` interface and keep
Markdown/HTML consistent with neighbouring handlers.

## 4. Translations

`internal/infrastructure/i18n/translations.go` holds `map[Language]map[string]string` for
`English`, `Spanish`, `Russian` and `German` (`i18n.Supported`). Add the same key to **all four**.

- Go formatting verbs: `"menu.help": "❓ Help"`, `"help.header": "Commands for %s:"`.
- Look up with `i18n.T(lang, "menu.help")` or `i18n.T(lang, "help.header", name)`.
- Use the stored preference (`users.preferred_language`); do not read Telegram's locale directly.
- A missing key silently falls back to English and then to the key itself — grep for the key
  afterwards to confirm four hits.

## 5. Wizard input

If the feature collects free text, photos or videos, wire it in `cmd/bot/main.go`:

- text → `useCase.HandleWizardText`
- photo → `useCase.HandleWizardPhoto` / `HandleRoastPhoto`
- video → `useCase.HandleWizardVideo`
- cancel/back callbacks → `HandleCallbackQuery`

Store state in the existing per-chat wizard structs; do not add global maps.

## 6. Docs (same change)

- `ENDPOINTS.md` — required by the README maintenance rule: command, menu label, callbacks,
  wizard steps and outcomes.
- `ROADMAP.md` — tick the item and mark it implemented if it exists there.

## 7. Validate

```bash
gofmt -l . && go vet ./...
go test ./...
go build ./cmd/bot
```

Manually trace `/cmd` and the menu button in every language you touched.

If the same capability must exist in the web UI, add the REST route with `api-endpoint` and the
screen with `frontend`.
