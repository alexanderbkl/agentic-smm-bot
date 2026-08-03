# Telegram Bot Endpoints

This document catalogs **only the currently implemented** Telegram bot entry points: slash
commands, persistent reply-keyboard menu buttons, inline-keyboard callback actions, and the
free-text wizard steps they trigger.

It exists to:

1. Be compared against [`ROADMAP.md`](./ROADMAP.md) to see what has already been built vs. what's
   still planned.
2. Serve as a base for a future REST and/or GraphQL API — each entry point below is a candidate
   for a corresponding `resource`/`action` pair (e.g. `POST /clients`, `mutation createClient`).

> **Maintenance rule:** whenever a Telegram command, menu button, or callback action is added,
> renamed, or changed, this file must be updated in the same change. See the note in `README.md`.

Routing source of truth: [`cmd/bot/main.go`](./cmd/bot/main.go) (command/message dispatch) and
[`internal/application/bot_usecase.go`](./internal/application/bot_usecase.go) +
[`internal/application/client_usecase.go`](./internal/application/client_usecase.go) (handlers).

---

## Slash commands

| Command | Handler | Description |
|---|---|---|
| `/start` | `BotUseCase.HandleStart` | Auth & onboarding entry point. Looks up (or creates) the user by `telegram_id`, updates `last_seen`, and replies with a greeting plus the persistent main menu keyboard, all rendered in the user's preferred language. |
| `/language` | `BotUseCase.HandleLanguageButton` | Shows an inline keyboard listing every supported language (see below). Equivalent to tapping the **🌐 Language** menu button. |
| `/create_post` | `BotUseCase.HandleCreatePostCommand` | Shortcut that delegates to the same client list shown by **My Clients** (`HandleMyClientsButton`), since post creation requires an active client. |
| `/cancel` | handled inline inside `BotUseCase.HandleWizardText` | Cancels any in-progress "New Client"/"Edit Client" wizard for the current chat and confirms the cancellation. Only meaningful while a client wizard is active. |
| `/skip` | handled inline inside `BotUseCase.handlePostWizardText` | Sent as the topic reply during the "Create Post" wizard to skip giving a topic and let the LLM pick one freely. |

## Persistent menu buttons (reply keyboard)

Rendered by `mainMenuButtons` after `/start` or a language change, matched via
`MatchesMenuButton` (language-independent).

| Button (i18n key) | Handler | Description |
|---|---|---|
| **➕ New Client** (`menu.new_client`) | `BotUseCase.HandleNewClientButton` | Starts the "New Client" creation wizard (see below). |
| **📋 My Clients** (`menu.my_clients`) | `BotUseCase.HandleMyClientsButton` | Lists the user's clients as an inline keyboard (one button per client, `client_menu:<id>`). If none exist, replies that there are no clients yet. |
| **📝 Create Post** (`menu.create_post`) | `BotUseCase.HandleCreatePostCommand` | Same as `/create_post`: shows the client list to pick which client to generate content for. |
| **🌐 Language** (`menu.language`) | `BotUseCase.HandleLanguageButton` | Same as `/language`. |

> **Note:** the **☎️ Support** menu button (`menu.support`) is currently rendered as part of the
> main menu keyboard but has **no dedicated handler** wired in `cmd/bot/main.go`; tapping it falls
> through to `HandleUnrecognizedText`. It is intentionally omitted from the sections below because
> it is not yet an implemented endpoint.

## Free text (fallback)

| Trigger | Handler | Description |
|---|---|---|
| Any text not matching a command/button, with no active wizard | `BotUseCase.HandleUnrecognizedText` | Replies that no valid response could be produced for the given text, in the user's preferred language. |
| Any text while a client wizard is active | `BotUseCase.HandleWizardText` → `finishWizard` | Feeds the "New Client"/"Edit Client" wizard (see below). |
| Any text while a "Create Post" topic prompt is pending | `BotUseCase.HandleWizardText` → `handlePostWizardText` | Feeds the "Create Post" wizard (see below). |

---

## Wizards (multi-step, in-memory, per chat ID)

### New Client / Edit Client wizard

Triggered by **New Client** (create mode) or the **✏️ Edit** button on a client profile (edit
mode). State (`clientWizardState`) is kept in memory only and is lost on process restart.

Steps, asked in order (`wizardFieldOrder`):

1. **Name** (`wizard.prompt.name`)
2. **Material** (`wizard.prompt.material`)
3. **Goals** (`wizard.prompt.goals`)
4. **Platform** (`wizard.prompt.platform`)
5. **Language** (`wizard.prompt.language`)

Behavior:
- `/cancel` at any step aborts the wizard and confirms cancellation.
- In edit mode, sending `-` keeps the field's current value unchanged; every prompt also shows the
  current value and an edit hint.
- On completion:
  - **Create mode** → persists a new `clients` row (`ClientRepository.Create`), confirms creation,
    and shows the updated client list.
  - **Edit mode** → persists the update (`ClientRepository.Update`), confirms the update, and shows
    the client's profile screen. If the client was deleted mid-edit, replies that it was removed.

### Create Post wizard

Triggered by the **🚀 Generate Content** button on a client's menu (`client_generate:<id>`).

1. Bot asks for a topic (`create_post.ask_topic`).
2. User replies with free text, or `/skip` to let the LLM choose freely.
3. Bot calls the LLM (`LLMProvider.GeneratePostIdeas`) with the client's system prompt, the topic,
   and the user's language, and sends back 3 caption/hashtags/image-prompt variations, each with
   its own **💾 Save** / **🔄 Regenerate** and **🎨 DALL-E** inline buttons (see
   callback actions below).

### Image generation (per-variation, per-client)

Triggered by the **🎨 Generate with DALL-E** button under each
of the 3 Create Post wizard variations, or reviewed later via the **🖼 Images** entry on a client's
menu.

1. Tapping a provider button calls `ports.ImageProvider.GenerateImage` (implemented by
   `internal/adapters/image/dalle.go`) with that
   variation's `image_prompt`.
2. The resulting image bytes are written to disk under `IMAGES_STORAGE_DIR` (default `../images`,
   i.e. an `images/` folder one level above the project root) as
   `<unix-nano-timestamp>_<random-hex-id>.<ext>`, and a `generated_images` row is inserted with the
   prompt text, the absolute file path, the provider, and status `cached`.
3. The bot replies with the photo and **💾 Keep for this post** / **🚫 Discard** buttons.
4. From the **🖼 Images** list (`client_images` callback), every image generated for a client is
   shown the same way, with **💾 Keep for this post** / **🚫 Discard** (while still `cached`) or
   **🗑 Delete** (once already `saved` to a post) buttons.

### Post listing & deletion (per-client)

Triggered by the **📄 View Posts** entry on a client's menu.

1. `client_posts` (`sendClientPosts`) lists every saved `post_drafts` row for that client, each
   rendered as its caption/hashtags/status text followed by any `generated_images` already
   attached to it (`GeneratedImageRepository.ListByPostDraftID`), and a **🗑 Delete post** button.
2. Tapping **🗑 Delete post** (`post_remove`) shows a **✅ Confirm remove** / **❌ Cancel**
   confirmation prompt, mirroring the client removal flow.
3. Confirming (`post_remove_confirm`) deletes every generated image attached to that post draft
   (both the `generated_images` DB row and its file on disk via `imagestore.Delete`), then deletes
   the `post_drafts` row itself, confirms the removal, and re-renders the updated posts list.
4. Every post draft that isn't already `published` and has at least one attached image also gets a
   **🚀 Publish to Instagram** button (see "Instagram publishing" below).

### Instagram publishing (per-client)

Publishing to Instagram requires two things: the client must have Instagram Graph API credentials
connected (**🔗 Connect Instagram** on the client menu), and the post draft must have at least one
attached image.

1. **🔗 Connect Instagram** (`client_connect_instagram`) starts a 2-step wizard
   (`startInstagramWizard`/`handleInstagramWizardText`) that prompts for the Instagram
   Business/Creator account ID, then the Meta Graph API access token, and persists both via
   `ClientRepository.UpdateInstagramCredentials` (`clients.instagram_account_id` /
   `instagram_access_token` / `instagram_token_expires_at`). Send `/cancel` at any time to stop,
   same as the other wizards.
2. Once a post draft has an image attached, its listing (`client_posts`) shows a
   **🚀 Publish to Instagram** button (`post_publish`).
3. Tapping it (`publishPostDraft`) checks the post isn't already published, that the client has
   Instagram credentials (`domain.Client.HasInstagramCredentials`) and that a `SocialPublisher` is
   configured, uploads the first attached image to a publicly reachable URL via `ObjectStorage`
   (required — Meta's Graph API must be able to fetch the image itself), then calls
   `SocialPublisher.PublishPost` (`internal/adapters/publisher/instagram.go`), which creates a
   media container, polls until it's ready, and publishes it. On success the post draft's status is
   flipped to `published` and the bot replies with the returned Instagram media ID.

---

## Inline keyboard callback actions

Routed through `BotUseCase.HandleCallbackQuery`, using the callback data format `action` or
`action:payload` (`action:index:payload` for post-save). Every callback query is acknowledged
(`AnswerCallbackQuery`) regardless of outcome.

| Callback action | Payload | Handler | Description |
|---|---|---|---|
| `set_language` | language code | `setLanguage` | Persists the chosen language to `users.preferred_language`, confirms the change, and re-sends the main menu keyboard translated into the new language. |
| `client_list` | — | `sendClientList` | Re-renders the inline list of the user's clients (e.g. via the "⬅️ Back to clients" button). |
| `client_menu` | client ID | `sendClientMenu` | Shows a client's action menu: **🚀 Generate Content**, **👤 Profile**, **📄 View Posts**, **🖼 Images**, **🔗 Connect Instagram**, **⬅️ Back to clients**. |
| `client_generate` | client ID | `sendClientGenerate` | Starts the Create Post wizard for that client (see above). |
| `client_profile` | client ID | `sendClientProfileFor` | Shows the client's profile (name, material, goals, platform, language, status) with **✏️ Edit**, **🗑 Remove**, **⬅️ Back** buttons. |
| `client_edit` | client ID | `startEditWizard` | Starts the Edit Client wizard, pre-filled with the client's current values. |
| `client_remove` | client ID | `sendClientRemoveConfirmation` | Shows a **✅ Confirm remove** / **❌ Cancel** confirmation prompt. |
| `client_remove_confirm` | client ID | `removeClient` | Deletes the client (`ClientRepository.Delete`), confirms removal, and shows the updated client list. |
| `client_images` | client ID | `sendClientImages` | Lists every generated image for that client (photo + prompt + provider + status), each with Keep/Discard or Delete buttons depending on whether it's already saved to a post. |
| `client_posts` | client ID | `sendClientPosts` | Lists every saved post draft for that client (caption + hashtags + status), together with any images already attached to it, each with a **🗑 Delete post** button. |
| `post_save` | `<variationIndex>:<clientID>` | `savePostDraft` | Persists the chosen generated post variation as a `post_drafts` row (status `draft`) and confirms the save. Requires the in-memory generated-ideas cache for that chat/client to still be valid, otherwise replies that the session expired. |
| `post_regen` | client ID | `regeneratePostIdeas` | Re-runs `LLMProvider.GeneratePostIdeas` with the same client/topic context and re-sends 3 new variations. Requires the same in-memory cache as `post_save`. |
| `post_remove` | post draft ID | `sendPostRemoveConfirmation` | Shows a **✅ Confirm remove** / **❌ Cancel** confirmation prompt for deleting a saved post draft. |
| `post_remove_confirm` | post draft ID | `removePostDraft` | Deletes the post draft and every `generated_images` row/file attached to it, confirms removal, and re-renders the client's posts list. |
| `img_gen` | `<variationIndex>:<clientID>:<provider>` | `generateImage` | Calls the chosen `ImageProvider` (`dalle`) with that variation's `image_prompt`, stores the resulting image on disk and in `generated_images` (status `cached`), and replies with the photo plus Keep/Discard buttons. Requires the same in-memory ideas cache as `post_save`. |
| `img_keep` | generated image ID | `keepImage` | Saves the post draft for the image's variation (if not already saved) and links the image to it, flipping its status to `saved`. |
| `img_delete` | generated image ID | `removeImage` (discard=false) | Deletes an already-`saved` image: removes the DB row and the file on disk. |
| `img_discard` | generated image ID | `removeImage` (discard=true) | Drops an image still only sitting in the wizard's `cached` state: same DB row + file deletion as `img_delete`, exposed as a distinct action/label for images never attached to a saved post. |
| `client_connect_instagram` | client ID | `startInstagramWizard` | Starts the 2-step wizard that collects and persists the client's Instagram Graph API account ID and access token (see "Instagram publishing" above). |
| `post_publish` | post draft ID | `publishPostDraft` | Publishes the post draft's first attached image to Instagram via `SocialPublisher`, marking it `published` on success (see "Instagram publishing" above). |

### Client profile sub-actions (nested under `client_profile`)

- **✏️ Edit** → `client_edit:<id>`
- **🗑 Remove** → `client_remove:<id>` → confirmation → `client_remove_confirm:<id>`
- **⬅️ Back** → `client_menu:<id>`

### Client menu sub-actions (nested under `client_menu`)

- **🚀 Generate Content** → `client_generate:<id>` → Create Post wizard
- **👤 Profile** → `client_profile:<id>`
- **📄 View Posts** → `client_posts:<id>` → saved posts list
- **🖼 Images** → `client_images:<id>` → generated images list
- **🔗 Connect Instagram** → `client_connect_instagram:<id>` → Instagram credentials wizard
- **⬅️ Back to clients** → `client_list`

### Post variation sub-actions (nested under each generated variation)

- **💾 Save** → `post_save:<variationIndex>:<clientID>`
- **🔄 Regenerate** → `post_regen:<clientID>`
- **🎨 DALL-E** → `img_gen:<variationIndex>:<clientID>:dalle`

### Generated image sub-actions (nested under a generated image, right after generation or in the `client_images` list)

- **💾 Keep for this post** → `img_keep:<imageID>`
- **🚫 Discard** (image still `cached`, never saved to a post) → `img_discard:<imageID>`
- **🗑 Delete** (image already `saved` to a post) → `img_delete:<imageID>`

### Saved post sub-actions (nested under each post in the `client_posts` list)

- **🗑 Delete post** → `post_remove:<postDraftID>` → confirmation → `post_remove_confirm:<postDraftID>`
- **🚀 Publish to Instagram** (only while the post isn't `published` and has an attached image) → `post_publish:<postDraftID>`

---

## Supported languages (`/language` picker)

Each row in the `set_language` inline keyboard corresponds to one supported `i18n.Language`
(English, Spanish, Russian, German — see `internal/infrastructure/i18n`). Tapping one calls the
`set_language:<code>` callback described above.
