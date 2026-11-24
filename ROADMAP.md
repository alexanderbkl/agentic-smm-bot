### Telegram Bot Architecture & Command Roadmap

Here is the structured command map and routing architecture for your backend. Commands are designed as clean entry points, while `/callback_queries` manage the multi-step interactive flows.

### Recent implementation updates

* **Video Studio shorts controls:** users pick the shorts length range (Auto, < 30 s, 30 s–1 min, 1–2 min for TikTok monetization, 2–3 min) and count (Auto or 1–5) in the bot (`vs:len:*`, `vs:cnt:*`) and the web upload card (`shorts_length`/`shorts_count`). Shorts selection now blends speech with an audio/motion/scene-cut excitement curve (`vf activity`) and a cheap vision model (`VIDEO_VISION_PROVIDER`/`VIDEO_VISION_MODEL`, default Gemini 2.5 Flash-Lite) ranks candidate frame grids, so low-narration videos such as fights get their best moments. Each short opens with a title overlay in the caption style.
* Added **🎬 Video Studio**: long-form video uploads are transcribed (whisper.cpp), translated into English, Spanish, Russian and German, and cut into up to five vertical shorts. It is available in the Telegram bot (`/video`, `menu.video_studio`, `vs:*`) and the web app (`/video-studio`), backed by `/api/v1/video-projects` and a background River `video` queue. The bot delivers shorts and SRT files into the chat; large uploads are routed to the web studio because of Telegram's download cap.
* Image generation buttons under post variations were generalized from hardcoded DALL-E wording to provider-agnostic **🎨 Generate Image** routing through `ports.ImageProvider`.
* Added a standalone video generation path from client menu with media upload (image or short video), optional prompt + negative prompt, and cached result that can be attached to a draft later.
* Added direct custom media upload support inside create-post variation cards (**📤 Upload media**) with persistence as `provider=user_upload`.
* Added moderation interception for blocked image/video generation attempts: prompts are analyzed through `LLMProvider` and the explanation is returned to the user.
* Added per-asset cost tracking persistence (`cost_usd`) for generated images and videos.
* Removed the incorrect "keep for this post" action from standalone image-generation output.

* **`/start`** $\rightarrow$ `Auth & Onboarding Handler` — **[x] Implemented**
* Checks if the user exists in the database (`users` table, keyed by `telegram_id`).
* Returns a persistent reply keyboard with main actions: **[New Client]**, **[My Clients]**, **[Support]**.


* **`/new_client`** $\rightarrow$ `Client Onboarding Controller` — **[x] Implemented**
* Triggers a stateful wizard (Finite State Machine) to collect questionnaire data.
* `POST /api/v1/clients` $\rightarrow$ Stores base data: *Name, Material, Goals, Platform, Language*.
* $\rightarrow$ Triggers `Niche Analysis Worker` (Asynchronous LLM job to build the Target Persona/System Prompt).


* **`/clients`** $\rightarrow$ `Client Management View` — **[x] Implemented**
* `GET /api/v1/clients` $\rightarrow$ Returns an inline keyboard list of active clients.
* Selecting a client routes to: `Client Dynamic Context Switcher` (Locks the active client ID to the user's current session cache).
* Presents client-specific sub-menus via callback buttons:
* `cb_client_profile` $\rightarrow$ View/Edit settings.
* `cb_client_generate` $\rightarrow$ Direct jump to content creation.




* **`/create_post`** $\rightarrow$ `Content Engine Router` — **[x] Implemented**
* Validates if a client session is locked; if not, redirects to `/clients`.
* **[x] LLM choice**: inline keyboard **🤖 ChatGPT (GPT-4o)** / **🌟 Gemini** before the topic prompt; token-based `cost_usd` and provider stored on the saved draft.
* `GET /api/v1/llm/post-ideas` $\rightarrow$ Injects client system prompt + current input. Returns 3 variations + tags.
* `GET /api/v1/llm/image-prompt` $\rightarrow$ Generates standard prompt strings optimized for DALL-E.

#### 🖼 Image Generation from Wizard Context — **[x] Implemented**

Each of the 3 generated post drafts already carries its own `image_prompt`, derived from
the same client system prompt + topic context used for the caption/hashtags. Instead of the
prompt being a dead-end string, the wizard now lets the user turn it directly into an image
without leaving the flow:

* Below each of the 3 post/image-prompt drafts, two new inline buttons are rendered:
  **🎨 DALL-E**. Tapping immediately calls the 
  provider with that variation's `image_prompt` (plus the client's system prompt context) —
  no extra copy/paste round-trip through an external tool.
* This is implemented as a `ports.ImageProvider` hexagonal port with one adapter per
  provider (`internal/adapters/image/dalle.go`),
  selected via a small factory (`internal/adapters/image/factory.go`) so the application
  layer only depends on the `ImageProvider` interface, never on a concrete vendor SDK/HTTP
  client. Both adapters are wired simultaneously (unlike the single-provider `LLM_PROVIDER`
  setting) since the user picks per-tap which one to use.
  * `DALLEProvider` calls OpenAI's `POST /v1/images/generations` (model configurable via
    `IMAGE_MODEL`, default `dall-e-3`) using `OPENAI_API_KEY`.
* **Storage:** every generated image is saved to disk **and** recorded in the database —
  the raw image bytes are written to a project-level `images/` directory that sits **one
  level above the repository root** (`../images` relative to the working directory,
  configurable via `IMAGES_STORAGE_DIR`), named
  `<unix-nano-timestamp>_<random-hex-id>.<ext>` so paths are collision-free and sortable by
  creation time. The DB row (`generated_images` table) stores the **prompt text** used and
  the **absolute file path** on disk, plus the provider name, owning client/user, optional
  linked `post_draft_id`, and a lifecycle `status` (`cached` → `saved`/`discarded`).
* **UX after generation:** the bot replies with the generated photo and three inline
  buttons so the user decides what happens to it:
  * **💾 Keep for this post** — persists the image against the post draft (saving the draft
    first if it hasn't been saved yet) and flips its status to `saved`.
  * **🗑 Delete** — removes an already-`saved` image from the post (deletes the DB row and
    the file on disk).
  * **🚫 Discard** — drops an image that is still only sitting in the wizard's in-memory
    cache/`cached` DB status (never attached to a post), deleting the DB row and file the
    same way `Delete` does, but exposed as a distinct action/label so the user's mental
    model matches "this never became part of a saved post".
* **Listing:** a new **🖼 Images** entry on the client menu lists every generated image
  for that client (thumbnail + prompt + provider + status), each with its own
  Keep/Delete/Discard buttons, so users can review what's been generated for a client's
  posts at any time, not just immediately after generation.

#### 🎬 Image-to-Video Generation (Wan 2.5 via fal.ai) — **[x] Implemented**

**[x] Video model choice**: both the image-to-video and standalone video wizards offer **🎥 Wan 2.5 (fal.ai)** / **🌌 xAI Imagine Video** (xAI direct API); `generated_videos.cost_usd` is per-second based (`unit_price × duration`).

Every generated image now carries its own **🎬 Generate Video** button, turning the static
frame into a short (5–10s) motion clip suitable for stitching into an Instagram Reel or
YouTube Short:

* Tapping **🎬 Generate Video** calls `ports.VideoProvider.GenerateVideo`, implemented by
  `internal/adapters/video/fal_wan25.go` against fal.ai's queue REST API
  (`fal-ai/wan-25-preview/image-to-video` by default, configurable via `WAN_VIDEO_MODEL`),
  with a fixed cinematic motion prompt (`ports.DefaultMotionPrompt` — subtle
  camera/environmental movement only, per fal.ai's guidance to avoid AI motion artifacts)
  and the source image turned into a public HTTPS URL (fal.ai cannot fetch local file
  paths, so this reuses the same `ports.ObjectStorage` upload path already required for
  Instagram publishing).
  * Output resolution (`WAN_VIDEO_RESOLUTION`, default `720p`) and duration in seconds
    (`WAN_VIDEO_DURATION`, default `"5"`) are configurable. Wan 2.5's API has **no
    `aspect_ratio` input** — the output inherits the source image's orientation, so a
    portrait source image (`DALLE_IMAGE_SIZE=1024x1792`) is required for a native 9:16
    output instead of relying on center-cropping.
* **Polling instead of webhooks:** this bot has no inbound HTTP server (Telegram
  long-polling only), so `FalWan25Provider` submits the job then polls fal.ai's
  `status_url` synchronously (every 3s, up to ~3 minutes) before downloading the finished
  `.mp4`, mirroring the existing Instagram publish-status polling pattern in
  `internal/adapters/publisher/instagram.go`. A real webhook listener would need a
  publicly reachable HTTP endpoint, which is out of scope for the current polling-only bot
  architecture.
* **Storage:** exactly like images, every generated video is saved to disk **and**
  recorded in the database — raw bytes are written to a project-level `videos/` directory
  one level above the repository root (`../videos`, configurable via
  `VIDEOS_STORAGE_DIR`), named the same collision-free way. The DB row
  (`generated_videos` table) stores the motion prompt, the absolute file path, the
  provider, owning client/user, a nullable link back to the source `generated_images` row,
  an optional linked `post_draft_id`, and the same `cached` → `saved`/`discarded`
  lifecycle `status` as images.
* **UX after generation:** the bot replies with the generated video and
  **💾 Keep for this post** / **🚫 Discard** buttons, identical in behavior to the image
  flow (Keep saves the post draft if needed and attaches the video; Discard/Delete removes
  the DB row and file).
* **Listing:** a new **🎬 Videos** entry on the client menu (`sendClientVideos`) lists every
  generated video for that client, mirroring the **🖼 Images** listing.
* **Cleanup:** deleting a post draft (`removePostDraft`) now also deletes every
  `generated_videos` row/file attached to it, in addition to images, so no orphaned video
  files or rows are left behind.
* **Not implemented (out of scope for this change):** FFmpeg stitching of multiple 5s
  clips into a longer voiceover-synced Reel, subtitle/`.ASS` overlay generation, background
  music mixing, and direct publishing of the finished video to YouTube (Instagram Reel
  publishing of a single generated video is implemented — see "Post Listing & Deletion"
  below). The ChatGPT script + TTS voiceover step described in some planning docs is also
  not wired up — this feature only covers turning one already-generated image into one
  motion clip.

#### 🖼 Image Generation from Example Photos & Photo Editing — **[x] Implemented**

Two new client-menu buttons — **🖼 Generate from photos** and **✏️ Edit a photo** — cover the two
image-input flows requested on top of the existing text-prompt-only DALL-E generation:

* Both are implemented as one small in-memory wizard (`imageWizardState` /
  `startImageWizard`/`HandleWizardPhoto`/`handleImageWizardText`/`finishImageWizard` in
  `internal/application/client_usecase.go`), differing only in `maxImages` (5 vs. 1), so the
  hexagonal port/adapter split stays identical to the existing image/video generation features.
* **Ports:** `ports.ImageProvider` gained a second method, `EditImage(ctx, ImageEditRequest)`,
  alongside the existing `GenerateImage`. `ImageEditRequest` carries a prompt plus 1-
  `ports.MaxEditImages` (5) `ImageInput{Data, Filename}` source images. `ports.TelegramSender`
  gained `DownloadFile(fileID)` so the application layer can fetch user-uploaded photos without
  depending on the Telegram Bot API SDK directly.
* **Adapters:** `DALLEProvider.EditImage` (`internal/adapters/image/dalle.go`) calls OpenAI's
  `POST /v1/images/edits` as a multipart request (repeated `image[]` fields for >1 source image),
  using a separate `DALLE_EDIT_MODEL`/`DALLE_EDIT_IMAGE_SIZE` pair (default `gpt-image-1` /
  `1024x1536`) since dall-e-3 — the default *generation* model — doesn't support the edits
  endpoint (only dall-e-2 and the GPT Image family do, per OpenAI's docs).
  `telegram.Client.DownloadFile` resolves a Telegram `file_id` to its temporary CDN URL
  (`bot.GetFileDirectURL`) and downloads the bytes.
* **Flow:** tapping either button starts the wizard, which asks the user to send their photo(s)
  (`cmd/bot/main.go`'s `handlePhotoMessage` feeds each `update.Message.Photo` into
  `HandleWizardPhoto`), accepts `/done` to stop early once at least one photo is uploaded, and
  then asks for the prompt describing what to compose/edit; a photo sent with a caption completes
  "edit a photo" in a single message.
* **Same post-generation flux as the rest of the bot:** the edited/composed image is stored on
  disk and in `generated_images` (status `cached`, `variation_index = -1` since it isn't tied to
  one of the 3 Create Post wizard LLM variations) and replied with the exact same
  **💾 Keep for this post** / **🚫 Discard** + **🎬 Generate Video** buttons as `generateImage`.
  Keeping it creates a `post_drafts` row directly from the prompt (rather than from an LLM-ideas
  cache) and attaches the image, after which it flows through the existing **📄 View Posts** /
  **🚀 Publish to Instagram** / **🕒 Schedule Post** / **🗑 Delete post** actions, and
  **🎬 Generate Video** continues into the existing Wan 2.5 image-to-video flow, exactly per the
  requirement that both new flows "have the same flux as default post generation."

#### 📄 Post Listing & Deletion — **[x] Implemented**

A new **📄 View Posts** entry on the client menu (`client_posts` callback) lists every
`post_drafts` row saved for that client, showing its caption, hashtags, and status, followed
by any `generated_images` **and `generated_videos`** already attached to it (images first,
then videos). Each listed post has its own **🗑 Delete post** button (`post_remove` →
`post_remove_confirm`), which — after a confirmation prompt — deletes the post draft **and**
every image and video attached to it, removing both the `generated_images`/`generated_videos`
database rows and their files on disk (via the same `imagestore.Delete` helper used for
standalone image/video discard/delete), so no orphaned files or rows are left behind.

Every post draft that isn't already `published` and has at least one attached image or video
also gets **🚀 Publish to Instagram** (`post_publish`) and **🕒 Schedule Post**
(`post_schedule`) buttons, attached to whichever media item is rendered last. If the draft has
an attached video, it takes precedence over any attached image (a video is generated *from* an
image, so it's the more "final" content) and is published as an **Instagram Reel** —
`internal/adapters/publisher/instagram.go` creates the media container with
`media_type=REELS` + `video_url` instead of `image_url`, and polls longer for it to finish
processing (videos take longer than photos to become ready). Otherwise the first attached
image is published as a regular photo post. Scheduling reuses the exact same
video-takes-precedence-as-Reel logic in the `publish_post` River job
(`internal/adapters/jobs/publish_post.go`) that runs at the scheduled time.


* **`/reels`** $\rightarrow$ `Short Form Video Planner`
* `GET /api/v1/llm/reels-ideas` $\rightarrow$ Pulls target audience pain points from the DB. Generates 3 hooks, audio concepts, and visual pacing descriptions.


* **`/stories`** $\rightarrow$ `Daily Engagement Engine`
* `GET /api/v1/llm/stories-sequence` $\rightarrow$ Generates a 3-to-5 frame narrative arc (e.g., Question sticker idea $\rightarrow$ Agitation $\rightarrow$ Solution/Offer).


* **`/schedule`** $\rightarrow$ `Publishing Queue Manager`
* Asks user to select a pending post draft from the cache.
* Prompts for a date/time string (parsed via natural language parser like `chrono-node`).
* `POST /api/v1/scheduler/enqueue` $\rightarrow$ Registers a payload in Redis/Celery or BullMQ.
* *Webhook Trigger* $\rightarrow$ Executes the platform API push and sends a notification message back to the Telegram chat. *****


* **`/competitors`** $\rightarrow$ `Market Intelligence Suite`
* Prompts the user to type in competitor handles or copy-paste text blocks.
* `POST /api/v1/analysis/competitors` $\rightarrow$ Summarizes strategy, gaps, and offers actionable growth checklists. *****


* **`/analytics`** $\rightarrow$ `Performance Dashboard`
* Prompts the user for a time frame or file upload.
* `GET /api/v1/analytics/weekly` $\rightarrow$ Reads direct API insights metrics OR parses user-uploaded CSV exports into an LLM-summarized report card. *****


* **`/auto_reply`** $\rightarrow$ `Conversational Webhook Config`
* Provides a toggle switch to activate or deactivate automated comment/DM responses.
* `PATCH /api/v1/webhooks/toggle` $\rightarrow$ Updates live event listener flags. *****



---

### ⚠️ Technical Risk Matrix

***** `/schedule` (Post Automation)

> **Warning:** Direct publishing via native APIs requires official Developer App verification from Meta and TikTok. If you use headless browser automation (like Puppeteer) to circumvent official API tokens, the client accounts will face immediate shadowbans or permanent suspension.

***** `/competitors` (Live Data Obstruction)

> **Warning:** You cannot scrape Instagram, TikTok, or LinkedIn directly from the backend without your server IPs getting instantly rate-limited or blocked by Cloudflare/Akamai defenses. This module must rely heavily on the user manually copy-pasting text or utilizing expensive third-party proxy scrapers (like Apify).

***** `/analytics` & `/auto_reply` (Walled Garden Constraints)

> **Warning:** True automated messaging and live metrics tracking require long-lived user access tokens (OAuth 2.0). Meta enforces a strict 60-day token expiration policy. Your system must implement robust token-refresh mechanics and a clean UI state for when clients inevitably disconnect, otherwise webhooks will silently fail.

---

Whenever you are ready, let me know, and we can map out the precise Mermaid sequence or state diagram for this architecture!