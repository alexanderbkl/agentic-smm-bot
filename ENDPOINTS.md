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

> **Web parity:** every user-facing flow below (standalone image/video generation, media libraries,
> the `/plan` content planner, post text/media editing, keep/discard, publishing) now also exists in
> the Next.js app. The REST mapping is documented in [`API.md`](./API.md) — see *Content plans*,
> *Editing a saved draft*, *Standalone images* and *Standalone videos*.

---

## Latest flow updates

- **🎬 Video Studio shorts settings:** the upload prompt (`vs:upload`) now carries an inline
  keyboard to pick the shorts **length** (`vs:len:<preset>` — Auto, < 30 s, 30 s–1 min, 1–2 min,
  2–3 min; 1–2 min is the TikTok Creator Rewards range) and **number** (`vs:cnt:<n>` — Auto or 1–5).
  Taps redraw the message in place and are stored with the project. Shorts are now chosen from
  audio/motion/scene-cut activity as well as speech, so fights or music videos without narration get
  their most intense moments; a cheap vision model ranks frame grids of the candidates. Every short
  opens with a ~3.5 s title overlay in the caption style.
- Added **🎬 Video Studio** (`/video`, `menu.video_studio`, `vs:*`): upload a video and the bot
  transcribes it, generates English/Spanish/Russian/German captions and delivers up to five vertical
  shorts. Telegram caps bot downloads at ~20 MB, so larger uploads are redirected to the web studio.
  Processing runs in the web API's River `video` queue; the bot polls in the background and pushes
  the shorts plus one SRT per language into the chat when the project is ready. See
  "Video Studio" below.
- Added **⚡ Newsjack Trend** (`client_newsjack`): paste a trending URL, tweet or headline; linked
  pages are previewed server-side (`internal/adapters/linkpreview`, public hosts only) and
  `LLMProvider.GenerateNewsjackIdeas` returns 3 variations bridging the trend to the client, shown
  with the usual Save/Regenerate/Modify/Generate Image buttons (Regenerate re-runs the newsjack).
- Added **🔥 Roast My Draft** (`client_roast`): send draft text or a photo (with optional caption);
  `LLMProvider.CritiqueDraft` answers as the client's target audience (vision for photos), in the
  user's language, with **🔥 Roast another draft** / **⬅️ Back** buttons.
- Added **🗓 One-Click Month** (`client_bulk_month`, `bulk_skip`): send a theme or tap **Skip**; the
  bot replies "⏳ Planning your month in the background…" and a background job
  (`internal/application/bulk_usecase.go`) creates 12 drafts with images and schedules them
  48–72 h apart at 10:00 in the user's timezone, then sends a summary.
- **Omni-channel captions:** every generated variation and saved draft now carries
  `caption_instagram` (long, hashtag-heavy, engagement prompt) and `caption_tiktok` (fast hook,
  minimal hashtags). `client_posts` shows snippets of both, and publishing (immediate or via the
  `publish_post` job) uses the caption for the target platform, falling back to `caption`.

- Added **TikTok publishing**: **🔗 Connect TikTok** (`client_connect_tiktok`) credentials wizard and
  **🚀 Publish to TikTok** (`post_publish_tiktok`) button, implemented by
  `internal/adapters/publisher/tiktok.go` (TikTok Content Posting API v2, submit-then-poll, mirroring
  the Instagram adapter). See "TikTok publishing" below.
- Added **LinkedIn publishing**: **🔗 Connect LinkedIn** (`client_connect_linkedin`, OAuth only) and
  **🚀 Publish to LinkedIn** (`post_publish_linkedin`), implemented by
  `internal/adapters/linkedinoauth` and `internal/adapters/publisher/linkedin.go` (LinkedIn REST
  `/rest/posts`, `/rest/images` and `/rest/videos`). See "LinkedIn publishing" below.
- Image/video generation (`img_gen`, `client_img_edit`/`client_img_from_examples` prompts, the
  standalone video/image-to-video wizards, and the new standalone image wizard) now runs in a
  background goroutine: the handler replies with **"⏳ Generating…"** immediately so the Telegram
  long-poll loop is never blocked, and the finished photo/video (or an error message) is pushed to
  the chat asynchronously once generation completes.
- Added standalone (detached, not tied to any post draft) image generation: **🎨 Generate Image**
  (`client_img_gen_standalone`) on the client menu prompts for a text-only prompt and saves the
  result to `generated_images` with `post_draft_id = NULL` and status `saved`; replies with
  **📎 Attach to New Draft** (reuses `img_keep`, which already creates a fresh draft for
  standalone images) instead of forcing a post to be created up front.
- `generated_images.cost_usd` / `generated_videos.cost_usd` are now computed deterministically
  instead of read from provider HTTP response headers: OpenAI/DALL-E costs come from a static
  model/size pricing matrix (`internal/adapters/image/pricing.go`), and fal.ai Wan 2.5 video costs
  come from `unit_price × WAN_VIDEO_DURATION`, fetched from fal.ai's pricing endpoint and cached
  in-memory with a TTL (falls back to a static/env-configurable unit price on fetch failure; see
  `internal/adapters/video/pricing.go`).
- Post variation image button is now generic **🎨 Generate Image** and routes through whichever `ports.ImageProvider` adapter is active.
- Added **📤 Upload media** action in post-variation cards (`post_upload_media`) to attach user-uploaded image/video directly to the created draft (`provider=user_upload`).
- Added standalone video wizard from client menu: **🎬 Generate standalone video** (`client_video_standalone`) supporting image upload or short video upload (last-frame extraction) + prompt/negative prompt.
- Standalone images created via **🖼 Generate from photos** / **✏️ Edit a photo** no longer show **Keep for this post**; they expose discard + video generation only.
- Added moderation interception messaging for blocked image/video generations with LLM-generated explanation.

## Slash commands

| Command | Handler | Description |
|---|---|---|
| `/start` | `BotUseCase.HandleStart` | Auth & onboarding entry point. Looks up (or creates) the user by `telegram_id`, updates `last_seen`, and replies with a greeting plus the persistent main menu keyboard, all rendered in the user's preferred language. With the deep-link payload `buy_credits` (`t.me/<bot>?start=buy_credits`, used by the web UI's `/credits` page) it also sends the Telegram Stars top-up options. |
| `/language` | `BotUseCase.HandleLanguageButton` | Shows an inline keyboard listing every supported language (see below). Equivalent to tapping the **🌐 Language** menu button. |
| `/weblogin` | `BotUseCase.HandleWebLoginButton` | Mints a one-time, 10-minute-lived login token and replies with a link to the Next.js web frontend (`{WEB_UI_BASE_URL}/login?token=...`). Equivalent to tapping the **🌐 Web UI Login** menu button. See [`API.md`](./API.md) for the web REST API this authenticates against. |
| `/create_post` | `BotUseCase.HandleCreatePostCommand` | Shortcut that delegates to the same client list shown by **My Clients** (`HandleMyClientsButton`), since post creation requires an active client. |
| `/video` | `BotUseCase.HandleVideoStudioButton` | Opens the **🎬 Video Studio** menu (upload a video, list projects, open the web studio). Equivalent to the `menu.video_studio` reply-keyboard button. |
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
| **🎬 Video Studio** (`menu.video_studio`) | `BotUseCase.HandleVideoStudioButton` | Same as `/video`: opens the Video Studio inline menu. |
| **🌐 Language** (`menu.language`) | `BotUseCase.HandleLanguageButton` | Same as `/language`. |
| **🌐 Web UI Login** (`menu.web_login`) | `BotUseCase.HandleWebLoginButton` | Same as `/weblogin`. Replies "not configured" if `WEB_UI_BASE_URL` is unset. |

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
| Any text or file while a Video Studio upload is pending | `BotUseCase.HandleVideoStudioText` / `HandleVideoStudioVideo` / `HandleVideoStudioDocument` | Feeds the Video Studio upload state: `/cancel` aborts, text re-prompts for a video, and a video or video document starts processing. |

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

1. When more than one LLM is configured, bot first asks which model to use via inline buttons
   (`post_llm` callback): **🤖 ChatGPT (GPT-4o)** or **🌟 Gemini** (`internal/adapters/llm/gemini.go`,
   wired through `llm.NewLLMProviders`). The choice is reused for regenerate/modify, and the
   provider plus token-based estimated `cost_usd` are stored on the saved `post_drafts` row.
2. Bot asks for a topic (`create_post.ask_topic`).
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
3. The bot replies with the photo, **💾 Keep for this post** / **🚫 Discard** buttons, and a
   **🎬 Generate Video** button (see "Video generation" below).
4. From the **🖼 Images** list (`client_images` callback), every image generated for a client is
   shown the same way, with **💾 Keep for this post** / **🚫 Discard** (while still `cached`) or
   **🗑 Delete** (once already `saved` to a post) buttons, plus **🎬 Generate Video**.

### Video generation (per-image, per-client)

Both video paths (**🎬 Generate Video** from an image and **🎬 Generate standalone video**) first ask
for the video model via inline buttons (`vid_prov` / `client_video_standalone_prov`):
**🎥 Wan 2.5 (fal.ai)** or **🌌 xAI Imagine Video** (`internal/adapters/video/xai.go`, xAI's direct
`/v1/videos/generations` + `/v1/videos/{request_id}` API, `XAI_API_KEY`/`XAI_VIDEO_MODEL`). The
Per-request limits are 10s for Wan 2.5 and 15s for xAI; the overall cap is 30s, so longer videos are
split into chunks, each seeded with the previous chunk's last frame (`internal/adapters/video/chunked.go`)
and stitched with ffmpeg. The choice is stored as `generated_videos.provider` (`wan25` / `xai`) with a duration-based `cost_usd`.

Triggered by the **🎬 Generate Video** button shown under a generated image, right after
generation or from the **🖼 Images** list.

1. Tapping it calls `ports.VideoProvider.GenerateVideo` (implemented by
   `internal/adapters/video/fal_wan25.go`, using fal.ai's Wan 2.5 image-to-video model) with a
   fixed cinematic motion prompt (`ports.DefaultMotionPrompt`) and a publicly reachable HTTPS URL
   for the source image, resolved via `resolvePublicImageURL` (requires `ports.ObjectStorage` to be
   configured — fal.ai cannot fetch local file paths, same constraint as Instagram publishing).
2. The adapter submits the job to fal.ai's queue API, polls for completion (every 3s, up to ~3
   minutes), then downloads the resulting `.mp4` bytes synchronously — there is no webhook/HTTP
   server in this bot, so generation blocks the chat until it finishes or times out, mirroring the
   existing Instagram publish-status polling pattern.
3. The resulting video bytes are written to disk under `VIDEOS_STORAGE_DIR` (default `../videos`)
   as `<unix-nano-timestamp>_<random-hex-id>.<ext>`, and a `generated_videos` row is inserted with
   the motion prompt, the absolute file path, the provider, a link back to the source
   `generated_images` row, and status `cached`.
4. The bot replies with the video and **💾 Keep for this post** / **🚫 Discard** buttons.
5. From the **🎬 Videos** entry on a client's menu (`client_videos` callback), every video
   generated for a client is shown the same way, with **💾 Keep for this post** / **🚫 Discard**
   (while still `cached`) or **🗑 Delete** (once already `saved` to a post) buttons.

> Note: Wan 2.5's API has no `aspect_ratio` input — the output inherits the source image's
> orientation. Set `DALLE_IMAGE_SIZE=1024x1792` (portrait) if you want a native 9:16 output for
> Instagram Reels/YouTube Shorts instead of a square/landscape source image.

### Image generation from examples / image editing (per-client)

Triggered by the **🖼 Generate from photos** or **✏️ Edit a photo** buttons on a client's menu.
Both start `imageWizardState` (`startImageWizard`), a short photo-collection wizard that shares the
same underlying vendor call — OpenAI's `images/edits` endpoint (`ports.ImageProvider.EditImage`,
implemented by `internal/adapters/image/dalle.go`, always using `DALLE_EDIT_MODEL`/
`DALLE_EDIT_IMAGE_SIZE` since dall-e-3 doesn't support this endpoint) — only the number of source
images differs:

1. **🖼 Generate from photos** asks for up to `ports.MaxEditImages` (5) example photos, composing a
   final image out of all of them plus a prompt. **✏️ Edit a photo** asks for exactly 1 photo plus a
   prompt describing what to change.
2. Each uploaded photo (`update.Message.Photo`, handled by `handlePhotoMessage` in
   `cmd/bot/main.go`) is downloaded via `ports.TelegramSender.DownloadFile` and appended to the
   wizard's in-memory state (`HandleWizardPhoto`). Sending `/done` once at least one photo has been
   uploaded moves straight to the prompt step without waiting for the max count; a photo sent with
   a caption in the same message treats that caption as the prompt immediately, letting "edit a
   photo" complete in a single message.
3. The next free-text message is used as the prompt (`handleImageWizardText`/`finishImageWizard`),
   which calls `EditImage` with the collected photos, then persists the result on disk and in
   `generated_images` (status `cached`, with a sentinel `variation_index` of `-1` since it isn't
   tied to one of the 3 Create Post wizard variations) — exactly mirroring `generateImage`'s reply:
   the photo plus **💾 Keep for this post** / **🚫 Discard** and **🎬 Generate Video** buttons.
4. From there the same flux as any other generated image applies: keeping it creates a post draft
   (using the prompt as its caption) and attaches the image, after which it's listed/published/
   scheduled/deleted like any other post (see "Post listing & deletion" and "Instagram publishing"
   below), and **🎬 Generate Video** continues into the normal video flow.
5. Send `/cancel` at any time to stop the wizard, same as the other wizards.

### Post listing & deletion (per-client)

Triggered by the **📄 View Posts** entry on a client's menu.

1. `client_posts` (`sendClientPosts`) lists every saved `post_drafts` row for that client, each
   rendered as its caption/hashtags/status text followed by any `generated_images` **and**
   `generated_videos` already attached to it (`GeneratedImageRepository.ListByPostDraftID` /
   `GeneratedVideoRepository.ListByPostDraftID`, images first, then videos), and a
   **🗑 Delete post** button.
2. Tapping **🗑 Delete post** (`post_remove`) shows a **✅ Confirm remove** / **❌ Cancel**
   confirmation prompt, mirroring the client removal flow.
3. Confirming (`post_remove_confirm`) deletes every generated image and video attached to that
   post draft (both the `generated_images`/`generated_videos` DB rows and their files on disk via
   `imagestore.Delete`), then deletes the `post_drafts` row itself, confirms the removal, and
   re-renders the updated posts list.
4. Every post draft that isn't already `published` and has at least one attached image or video
   also gets **🚀 Publish to Instagram** and **🕒 Schedule Post** buttons (see "Instagram
   publishing" below), attached to whichever media item is rendered last.

### Instagram publishing (per-client)

Publishing to Instagram requires two things: the client must have Instagram Graph API credentials
connected (**🔗 Connect Instagram** on the client menu), and the post draft must have at least one
attached image or video.

1. **🔗 Connect Instagram** (`client_connect_instagram`) first shows a guide (Meta Graph API/app, required
   permissions, how to get the account ID and token) with a **💬 Contact developer** button (and email) for
   getting the account added to the Meta app's authorized list (`CONTACT_EMAIL`/`CONTACT_TELEGRAM`), then starts a 2-step wizard
   (`startInstagramWizard`/`handleInstagramWizardText`) that prompts for the Instagram
   Business/Creator account ID, then the Meta Graph API access token, and persists both via
   `ClientRepository.UpdateInstagramCredentials` (`clients.instagram_account_id` /
   `instagram_access_token` / `instagram_token_expires_at`). Send `/cancel` at any time to stop,
   same as the other wizards.
2. Once a post draft has an image or video attached, its listing (`client_posts`) shows
   **🚀 Publish to Instagram** (`post_publish`) and **🕒 Schedule Post** (`post_schedule`) buttons.
3. Tapping **🚀 Publish to Instagram** (`publishPostDraft`) checks the post isn't already
   published, that the client has Instagram credentials (`domain.Client.HasInstagramCredentials`)
   and that a `SocialPublisher` is configured, then resolves the media to publish: if the draft has
   an attached video it takes precedence over any attached image (a video is generated *from* an
   image, so it's treated as the more "final" content) and is published as an **Instagram Reel**;
   otherwise the first attached image is published as a regular photo post. Either way the media is
   uploaded to a publicly reachable URL via `ObjectStorage` (required — Meta's Graph API must be
   able to fetch the media itself), then `SocialPublisher.PublishPost`
   (`internal/adapters/publisher/instagram.go`) creates a media container (`media_type=REELS` +
   `video_url` for videos, `image_url` for images), polls until it's ready (videos are allowed
   longer to process), and publishes it. On success the post draft's status is flipped to
   `published` and the bot replies with the returned Instagram media ID.
4. Tapping **🕒 Schedule Post** (`post_schedule`) starts a wizard prompting for a future
   `YYYY-MM-DD HH:MM` (UTC) date/time; on confirmation the draft is marked `scheduled` and a
   `publish_post` River job is enqueued in the same transaction (transactional outbox), which
   applies the exact same video-takes-precedence-as-Reel publish logic at the scheduled time (see
   `internal/adapters/jobs/publish_post.go`).

### TikTok publishing (per-client)

Publishing to TikTok requires the client to have TikTok Content Posting API credentials connected
(**🔗 Connect TikTok** on the client menu) and the post draft to have an attached **video** (TikTok's
Content Posting API only accepts video uploads, unlike Instagram which also accepts a still image).

1. **🔗 Connect TikTok** (`client_connect_tiktok`, `startTikTokWizard`): when `TIKTOK_CLIENT_KEY`,
   `TIKTOK_CLIENT_SECRET` and `TIKTOK_REDIRECT_URI` are set, the bot explains the steps and sends an
   **🎵 Authorize with TikTok** URL button (a signed 30-minute `state` binds client + chat). After the
   user approves, TikTok redirects to `GET /oauth/tiktok/callback` on `cmd/webapi`
   (`internal/adapters/tiktokoauth`), which exchanges the code, stores `open_id`, access/refresh tokens
   and expiries (`ClientRepository.UpdateTikTokOAuthTokens`) and messages the chat. Expired access
   tokens are refreshed automatically before publishing. If OAuth isn't configured, the bot falls back
   to a 2-step manual wizard (`open_id`, then access token) with an explanation of both values. Send
   `/cancel` at any time to stop the manual wizard. See `TIKTOK_CONNECTION.md`.
2. Once a post draft has a video attached, its listing (`client_posts`) also shows a
   **🚀 Publish to TikTok** (`post_publish_tiktok`) button alongside **🚀 Publish to Instagram**.
3. Tapping **🚀 Publish to TikTok** (`publishPostDraft` with `platform=tiktok`) checks the post
   isn't already published, that the client has TikTok credentials
   (`domain.Client.HasTikTokCredentials`), that a video is attached, and that a `SocialPublisher` is
   configured for TikTok, then uploads the video to a publicly reachable URL via `ObjectStorage`
   (required, same as Instagram) and calls `SocialPublisher.PublishPost`
   (`internal/adapters/publisher/tiktok.go`), which submits the video via
   `POST /post/publish/video/init/` (`source_info.source=PULL_FROM_URL`) and then polls
   `POST /post/publish/status/fetch/` until the async publish completes or fails, mirroring the
   submit-then-poll pattern used by the Instagram adapter. On success the post draft's status is
   flipped to `published` and the bot replies with the returned TikTok `publish_id`.
4. Scheduled posts (**🕒 Schedule Post**) always publish to Instagram; TikTok scheduling isn't
   wired into the schedule wizard yet, but the `publish_post` River job itself already supports a
   `platform` field so it can be extended to schedule TikTok publishes in the future (see
   `internal/adapters/jobs/publish_post.go`).

### LinkedIn publishing (per-client)

1. **🔗 Connect LinkedIn** (`client_connect_linkedin`, `startLinkedInWizard`): when `LINKEDIN_CLIENT_ID`,
   `LINKEDIN_CLIENT_SECRET` and `LINKEDIN_REDIRECT_URI` are set, the bot sends a **💼 Authorize with
   LinkedIn** URL button (OpenID Connect authorization-code flow, scopes `openid profile email
   w_member_social`; a signed 30-minute `state` binds client + chat). LinkedIn redirects to
   `GET /oauth/linkedin/callback` on `cmd/webapi` (`internal/adapters/linkedinoauth`), which exchanges the
   code, reads `sub` from `/v2/userinfo`, stores `linkedin_person_urn` (`urn:li:person:{sub}`), the access
   token and `linkedin_token_expires_at` (`ClientRepository.UpdateLinkedInCredentials`) and messages the
   chat. LinkedIn tokens last ~60 days and cannot be refreshed, so the profile shows the expiry and the
   user reconnects. Without OAuth configured the bot replies that LinkedIn isn't configured.
2. Saved drafts show a **💼 LinkedIn** caption snippet (`caption_linkedin`) and, when the client has
   LinkedIn credentials, a **🚀 Publish to LinkedIn** (`post_publish_linkedin`) button — also for
   text-only drafts, since LinkedIn is the only platform that can publish without media.
3. `publishPostDraft` with `platform=linkedin` uses `draft.CaptionFor("linkedin")` (`caption_linkedin`,
   falling back to `caption` + hashtags). The adapter (`LinkedIn-Version` header, default `202610`)
   publishes text via `POST /rest/posts`, images via `/rest/images?action=initializeUpload`, and videos via
   4MB-chunked `/rest/videos` uploads with `finalizeUpload` and polling for `AVAILABLE`. Commentary is
   capped at 3000 characters.
4. Scheduled posts use the River `publish_post` job: it publishes to Instagram, or to TikTok/LinkedIn for
   clients connected only to those (LinkedIn has no native scheduling API, so the job fires the publisher
   at the scheduled UTC time).

### Video Studio (per-user, `/video`)

The bot is a thin client over the web API's Video Studio: it creates the project, polls it and
delivers the results. The actual pipeline (ffmpeg + whisper.cpp + LLM) runs in `cmd/webapi`.

1. **🎬 Video Studio** (`/video` or `menu.video_studio`) opens an inline menu with **📤 Upload a video**,
   **📂 My videos** and a **🌐 Open web studio** URL (when `WEB_UI_BASE_URL` is set).
2. **Upload** (`vs:upload`) marks the chat as awaiting a video and shows the shorts settings keyboard:
   length (`vs:len:auto|under_30s|30s_1m|1m_2m|2m_3m`) and number of shorts (`vs:cnt:0..5`, 0 = Auto).
   Both default to Auto; each tap edits the settings message in place and re-arms the upload. The
   next video message or video document creates a `video_projects` row with those options; files over
   20 MB (Telegram's bot download cap) are refused with a web-studio link. Accepted uploads reply
   "🎬 Got …" and start a background watcher.
3. The watcher polls `GET /api/v1/video-projects/{id}` every 20 s for up to 90 min. On `ready` it sends
   the vertical shorts as videos (falling back to a web-studio link above 48 MB) and one SRT document
   per language; on `failed` it forwards the error.
4. **📂 My videos** (`vs:list`) and **📄 View video** (`vs:view`) show status, duration, detected
   language, AI summary and per-project actions: **💬 Captions** (`vs:captions`), **✂️ Shorts**
   (`vs:shorts`), **🔄 Refresh**, **🗑 Delete** (`vs:delete` → `vs:delete_confirm`).

---

## Inline keyboard callback actions

Routed through `BotUseCase.HandleCallbackQuery`, using the callback data format `action` or
`action:payload` (`action:index:payload` for post-save). Every callback query is acknowledged
(`AnswerCallbackQuery`) regardless of outcome.

| Callback action | Payload | Handler | Description |
|---|---|---|---|
| `set_language` | language code | `setLanguage` | Persists the chosen language to `users.preferred_language`, confirms the change, and re-sends the main menu keyboard translated into the new language. |
| `client_list` | — | `sendClientList` | Re-renders the inline list of the user's clients (e.g. via the "⬅️ Back to clients" button). |
| `client_menu` | client ID | `sendClientMenu` | Shows a client's action menu: **🚀 Generate Content**, **👤 Profile**, **📄 View Posts**, **🖼 Images**, **🎬 Videos**, **🖼 Generate from photos**, **✏️ Edit a photo**, **🎨 Generate Image**, **🎬 Generate standalone video**, **⚡ Newsjack Trend**, **🔥 Roast My Draft**, **🗓 One-Click Month**, **🔗 Connect Instagram**, **🔗 Connect TikTok**, **⬅️ Back to clients**. |
| `client_generate` | client ID | `sendClientGenerate` | Starts the Create Post wizard for that client (see above). |
| `client_profile` | client ID | `sendClientProfileFor` | Shows the client's profile (name, material, goals, platform, language, status) with **✏️ Edit**, **🗑 Remove**, **⬅️ Back** buttons. |
| `client_edit` | client ID | `startEditWizard` | Starts the Edit Client wizard, pre-filled with the client's current values. |
| `client_remove` | client ID | `sendClientRemoveConfirmation` | Shows a **✅ Confirm remove** / **❌ Cancel** confirmation prompt. |
| `client_remove_confirm` | client ID | `removeClient` | Deletes the client (`ClientRepository.Delete`), confirms removal, and shows the updated client list. |
| `client_images` | client ID | `sendClientImages` | Lists every generated image for that client (photo + prompt + provider + status), each with Keep/Discard or Delete buttons depending on whether it's already saved to a post, plus a **🎬 Generate Video** button. |
| `client_videos` | client ID | `sendClientVideos` | Lists every generated video for that client (video + provider + status), each with Keep/Discard or Delete buttons depending on whether it's already saved to a post. |
| `client_posts` | client ID | `sendClientPosts` | Lists every saved post draft for that client (caption + hashtags + status), together with any images **and videos** already attached to it, each with a **🗑 Delete post** button. |
| `post_save` | `<variationIndex>:<clientID>` | `savePostDraft` | Persists the chosen generated post variation as a `post_drafts` row (status `draft`) and confirms the save. Requires the in-memory generated-ideas cache for that chat/client to still be valid, otherwise replies that the session expired. |
| `post_regen` | client ID | `regeneratePostIdeas` | Re-runs `LLMProvider.GeneratePostIdeas` with the same client/topic context and re-sends 3 new variations. Requires the same in-memory cache as `post_save`. |
| `post_modify` | `<variationIndex>:<clientID>` | `startModifyPostVariationWizard` | Starts a wizard that asks "What changes would you like to make to variation [X]?", then calls `LLMProvider.ModifyPostIdea` with the client's system prompt, the cached variation's serialized text, and the user's free-text instructions; overwrites just that variation in the in-memory cache and re-sends the updated 3 variations. Requires the same in-memory cache as `post_save`. |
| `post_edit` | post draft ID, or `ID:action` | `handlePostEditCallback` | For unpublished drafts only (**✏️ Edit post**). Opens **📝 Change text** / **🖼 Change media** (`text`/`media`); text offers **✍️ Write my own text** (`text_own`) or **🤖 Generate with AI** (`text_ai`, instructions sent as the next message, applied via `ModifyPostIdea`); media offers **📤 Upload my own media** (`media_own`, next photo/video) or **🤖 Generate with AI** (`media_ai`, new image from the draft's image prompt). New media replaces the existing media; the updated post is re-sent. |
| `post_remove` | post draft ID | `sendPostRemoveConfirmation` | Shows a **✅ Confirm remove** / **❌ Cancel** confirmation prompt for deleting a saved post draft. |
| `post_remove_confirm` | post draft ID | `removePostDraft` | Deletes the post draft and every `generated_images`/`generated_videos` row/file attached to it, confirms removal, and re-renders the client's posts list. |
| `img_gen` | `<variationIndex>:<clientID>:<provider>` | `generateImage` | Calls the chosen `ImageProvider` (`dalle`) with that variation's `image_prompt`, stores the resulting image on disk and in `generated_images` (status `cached`), and replies with the photo plus Keep/Discard and Generate Video buttons. Requires the same in-memory ideas cache as `post_save`. |
| `client_img_prov` | `<mode>:<clientID>:<provider>` | `askImageProvider` / `startImageFlowWithProvider` | Image model picker (GPT Image / Nano Banana 2, with prices) shown before generate, from-examples and edit flows when more than one image provider is configured. |
| `bulk_media` | `<clientID>:<text\|image\|video>` | `bulkChooseMedia` | One-Click Month: chooses the media type before asking for the theme. |
| `plan:kind:<slot>[:<format>]` | slot index, optional format | content plan | Without format opens the 3-option (text/image/video) chooser; with format sets it for that slot. |
| `img_keep` | generated image ID | `keepImage` | Saves the post draft for the image's variation (if not already saved) and links the image to it, flipping its status to `saved`. |
| `img_delete` | generated image ID | `removeImage` (discard=false) | Deletes an already-`saved` image: removes the DB row and the file on disk. |
| `img_discard` | generated image ID | `removeImage` (discard=true) | Drops an image still only sitting in the wizard's `cached` state: same DB row + file deletion as `img_delete`, exposed as a distinct action/label for images never attached to a saved post. |
| `vid_gen` | `<generatedImageID>:<provider>` | `generateVideo` | Calls the chosen `VideoProvider` (`wan25`) with the source image (turned into a public URL), the fixed motion prompt, and a wizard-collected negative prompt + custom duration (5-30s, split into 5s/10s chunks and stitched together for durations over 10s), stores the resulting video on disk and in `generated_videos` (status `cached`), and replies with the video plus Keep/Discard buttons. |
| `vid_keep` | generated video ID | `keepVideo` | Saves the post draft for the video's variation (if not already saved) and links the video to it, flipping its status to `saved`. |
| `vid_delete` | generated video ID | `removeVideo` (discard=false) | Deletes an already-`saved` video: removes the DB row and the file on disk. |
| `vid_discard` | generated video ID | `removeVideo` (discard=true) | Drops a video still only sitting in the wizard's `cached` state: same DB row + file deletion as `vid_delete`, exposed as a distinct action/label for videos never attached to a saved post. |
| `client_connect_instagram` | client ID | `startInstagramWizard` | Starts the 2-step wizard that collects and persists the client's Instagram Graph API account ID and access token (see "Instagram publishing" above). |
| `client_connect_tiktok` | client ID | `startTikTokWizard` | Starts the 2-step wizard that collects and persists the client's TikTok `open_id` and Content Posting API access token (see "TikTok publishing" above). |
| `post_publish` | post draft ID | `publishPostDraft` (platform `instagram`) | Publishes the post draft to Instagram via `SocialPublisher`: an attached video takes precedence and is published as a Reel, otherwise the first attached image is published as a photo post; marks the draft `published` on success (see "Instagram publishing" above). |
| `post_publish_tiktok` | post draft ID | `publishPostDraft` (platform `tiktok`) | Publishes the post draft's attached video to TikTok via `SocialPublisher` (video-only; the button/post requires an attached video); marks the draft `published` on success (see "TikTok publishing" above). |
| `client_connect_linkedin` | client ID | `startLinkedInWizard` | Sends the **💼 Authorize with LinkedIn** OAuth URL button (or a "not configured" message when `LINKEDIN_*` settings are missing). |
| `post_publish_linkedin` | post draft ID | `publishPostDraft` (platform `linkedin`) | Publishes the draft to LinkedIn via `SocialPublisher` using `caption_linkedin`; text-only drafts are allowed. |
| `post_schedule` | post draft ID | `startScheduleWizard` | Starts the "Schedule Post" wizard, prompting for a future `YYYY-MM-DD HH:MM` (UTC) date/time; on confirmation the draft is marked `scheduled` and a `publish_post` job is enqueued to publish it (video-as-Reel or image) at that time. |
| `client_img_from_examples` | client ID | `startImageWizard` (mode `imageWizardModeFromExamples`) | Starts the "Generate from photos" wizard, asking for up to `ports.MaxEditImages` (5) example photos plus a prompt (see "Image generation from examples / image editing" above). |
| `client_img_edit` | client ID | `startImageWizard` (mode `imageWizardModeEdit`) | Starts the "Edit a photo" wizard, asking for 1 photo plus a prompt describing the edit. |
| `client_newsjack` | client ID | `startNewsjack` → `runNewsjack` | Asks "Paste a trending URL, tweet, or news headline:"; the next text message (`/cancel` aborts) is enriched with fetched link metadata and sent to `LLMProvider.GenerateNewsjackIdeas`. The 3 variations are cached like `client_generate` ideas, so `post_save`, `post_regen` (re-runs the newsjack), `post_modify` and `img_gen` all work. Requires credit for one text generation. |
| `client_roast` | client ID | `startRoast` → `runRoast` | Asks for a draft as text or a photo (photo caption is included). Runs `LLMProvider.CritiqueDraft` in the background with the client profile as the audience persona and replies with the critique plus **🔥 Roast another draft** (`client_roast:<id>`) / **⬅️ Back**. Photos are limited to 10 MB. |
| `client_bulk_month` | client ID | `startBulkMonthWizard` | Shows the estimated cost and asks for a general theme, with a **⏭ Skip (varied topics)** button (`bulk_skip:<id>`). Credit for the whole plan is checked before starting. |
| `bulk_skip` | client ID | `bulkSkip` → `startBulkMonth` | Starts the One-Click Month job without a theme. Sending a text theme instead starts it with that theme. Replies immediately with "⏳ Planning your month in the background…"; when done, sends a summary of created/scheduled posts with **📄 View Posts** / **⬅️ Back** buttons. |
| `client_img_gen_standalone` | client ID | `startStandaloneImageWizard` | Starts the "Generate Image" (detached, from-scratch) wizard: prompts for a text prompt, calls the default `ImageProvider.GenerateImage` in the background (see "Non-blocking media generation" above), and saves the result to `generated_images` with `post_draft_id = NULL` and status `saved`; replies with **📎 Attach to New Draft** (reusing `img_keep`), **🚫 Discard**, and **🎬 Generate Video** buttons. |
| `vs:menu` | — | `HandleVideoStudioButton` | Re-opens the Video Studio menu. |
| `vs:upload` | — | `beginVideoStudioUpload` | Asks for a video upload (video message or file attachment, ≤ 20 MB), marks the chat as pending and shows the shorts length/count keyboard (Auto by default). |
| `vs:len` | `auto`, `under_30s`, `30s_1m`, `1m_2m`, `2m_3m` | `updateVideoStudioUploadOptions` | Picks the shorts length range and redraws the settings message in place (unknown presets are ignored). |
| `vs:cnt` | `0`–`5` (`0` = Auto) | `updateVideoStudioUploadOptions` | Picks how many shorts to cut and redraws the settings message in place. |
| `vs:list` | — | `sendVideoStudioProjects` | Lists the user's 10 newest video projects with status and a **📤 Upload** button. |
| `vs:view` | project ID | `sendVideoStudioProject` | Shows one project (status, duration, detected language, caption/short counts, shorts settings, AI summary) with Captions, Shorts, Refresh, Delete and web-studio buttons. |
| `vs:captions` | project ID | `sendVideoStudioCaptions` | Sends one SRT file per language plus a link to VTT/full-video downloads. |
| `vs:shorts` | project ID | `sendVideoStudioShorts` | Sends each vertical short as a video message; clips over 48 MB fall back to a web-studio link. |
| `vs:delete` | project ID | `confirmVideoStudioDelete` | Shows a delete confirmation. |
| `vs:delete_confirm` | project ID | `deleteVideoStudioProject` | Deletes the project row and every generated file, then re-renders the menu. |

### Client profile sub-actions (nested under `client_profile`)

- **✏️ Edit** → `client_edit:<id>`
- **🗑 Remove** → `client_remove:<id>` → confirmation → `client_remove_confirm:<id>`
- **⬅️ Back** → `client_menu:<id>`

### Client menu sub-actions (nested under `client_menu`)

- **🚀 Generate Content** → `client_generate:<id>` → Create Post wizard
- **👤 Profile** → `client_profile:<id>`
- **📄 View Posts** → `client_posts:<id>` → saved posts list
- **🖼 Images** → `client_images:<id>` → generated images list
- **🎬 Videos** → `client_videos:<id>` → generated videos list
- **🖼 Generate from photos** → `client_img_from_examples:<id>` → up-to-5-photos + prompt wizard
- **✏️ Edit a photo** → `client_img_edit:<id>` → 1-photo + prompt wizard
- **🎨 Generate Image** (standalone, detached from any post) → `client_img_gen_standalone:<id>` → text-prompt-only wizard
- **🎬 Generate standalone video** → `client_video_standalone:<id>` → image/video-upload + prompt + negative prompt + duration (5-30s) wizard
- **⚡ Newsjack Trend** → `client_newsjack:<id>` → trend text/URL → 3 trend-bridging variations
- **🔥 Roast My Draft** → `client_roast:<id>` → draft text or photo → audience critique
- **🗓 One-Click Month** → `client_bulk_month:<id>` → theme or **Skip** (`bulk_skip:<id>`) → background bulk plan + auto-scheduling
- **🔗 Connect Instagram** → `client_connect_instagram:<id>` → Instagram credentials wizard
- **🔗 Connect TikTok** → `client_connect_tiktok:<id>` → TikTok credentials wizard
- **🔗 Connect LinkedIn** → `client_connect_linkedin:<id>` → LinkedIn OAuth authorization button
- **⬅️ Back to clients** → `client_list`

### Post variation sub-actions (nested under each generated variation)

- **💾 Save** → `post_save:<variationIndex>:<clientID>`
- **🔄 Regenerate** → `post_regen:<clientID>`
- **✏️ Modify with instructions** → `post_modify:<variationIndex>:<clientID>` → asks for free-text edit instructions, then applies them to just that variation via `LLMProvider.ModifyPostIdea`
- **🎨 Generate Image** → `img_gen:<variationIndex>:<clientID>:<provider>` — the label and `<provider>`
  are driven by whichever `ports.ImageProvider` is configured (e.g. `dalle`); the UI no longer
  hardcodes a vendor/model name (see `config.Config.DisplayImageProviderName` /
  `DISPLAY_IMAGE_PROVIDER_NAME`).

### Generated image sub-actions (nested under a generated image, right after generation or in the `client_images` list)

- **💾 Keep for this post** → `img_keep:<imageID>`
- **🚫 Discard** (image still `cached`, never saved to a post) → `img_discard:<imageID>`
- **🗑 Delete** (image already `saved` to a post) → `img_delete:<imageID>`
- **🎬 Generate Video** → `vid_gen:<imageID>:wan25`

### Generated video sub-actions (nested under a generated video, right after generation or in the `client_videos` list)

- **💾 Keep for this post** → `vid_keep:<videoID>`
- **🚫 Discard** (video still `cached`, never saved to a post) → `vid_discard:<videoID>`
- **🗑 Delete** (video already `saved` to a post) → `vid_delete:<videoID>`

### Saved post sub-actions (nested under each post in the `client_posts` list)

- **✏️ Edit post** → `post_edit:<postDraftID>` → text / media sub-menus
- **🗑 Delete post** → `post_remove:<postDraftID>` → confirmation → `post_remove_confirm:<postDraftID>`
- **🚀 Publish to Instagram** (only while the post isn't `published` and has an attached image or
  video) → `post_publish:<postDraftID>`
- **🚀 Publish to TikTok** (only while the post isn't `published`; TikTok requires an attached
  video) → `post_publish_tiktok:<postDraftID>`
- **🚀 Publish to LinkedIn** (only while the post isn't `published` and the client has LinkedIn
  connected; media is optional) → `post_publish_linkedin:<postDraftID>`
- **🕒 Schedule Post** (only while the post isn't `published`/`scheduled` and has an attached image
  or video) → `post_schedule:<postDraftID>`

---

## Supported languages (`/language` picker)

Each row in the `set_language` inline keyboard corresponds to one supported `i18n.Language`
(English, Spanish, Russian, German — see `internal/infrastructure/i18n`). Tapping one calls the
`set_language:<code>` callback described above.
