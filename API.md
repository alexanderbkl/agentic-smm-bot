# Web REST API

This document catalogs the REST API that backs the Next.js web frontend under [`web/`](./web),
served by the [`cmd/webapi`](./cmd/webapi) binary via [`internal/adapters/httpapi`](./internal/adapters/httpapi).
It exposes the same business rules as the Telegram bot (see [`ENDPOINTS.md`](./ENDPOINTS.md)),
implemented by [`internal/application/web_usecase.go`](./internal/application/web_usecase.go)
(`WebUseCase`), a driving adapter parallel to `BotUseCase` that reuses the same
`internal/ports` interfaces/`internal/adapters/postgres` repositories.

> **Maintenance rule:** whenever a route, request/response shape, or status code is added,
> renamed, or changed in `internal/adapters/httpapi`, this file, the OpenAPI generator
> (`web/scripts/generate-openapi.mjs` → `cd web && npm run openapi`) and the public docs in
> `web/content/docs` must be updated in the same change (`TestOpenAPISpecMatchesRoutes` checks
> the spec's paths against the router). See the note in `README.md`.

Public, human- and machine-readable versions of this reference are served by the web frontend:
`/docs` (developer hub with ⌘K search), `/openapi.json` (OpenAPI 3.1), `/llms.txt` and
`/llms-full.txt` (condensed/full Markdown for LLMs and AI agents).

## Running it

```sh
JWT_SECRET=... WEB_UI_BASE_URL=https://app.example.com make run-webapi
```

or directly: `go run ./cmd/webapi`. It shares the same Postgres database as `cmd/bot` (same
`DATABASE_URL`/`POSTGRES_*` env vars) and requires `JWT_SECRET` to be set. See
[`internal/infrastructure/config/config.go`](./internal/infrastructure/config/config.go) for all
recognized env vars (`WEB_API_PORT`, defaulting to `8080`; `WEB_API_CORS_ORIGIN` to allow the
Next.js dev/prod origin to call it from a browser; `WEB_UI_BASE_URL` used to build the one-time
login link sent by the Telegram bot's **🌐 Web UI Login** button/`/weblogin` command).

## Authentication

There is no username/password login. Instead:

1. In Telegram, the user taps **🌐 Web UI Login** (or sends `/weblogin`) — this is handled by
   `BotUseCase.HandleWebLoginButton`, which mints a one-time, 10-minute-lived opaque token
   (`domain.LoginToken`, persisted via `LoginTokenRepository`/`web_login_tokens` table) and
   replies with a link: `{WEB_UI_BASE_URL}/login?token=<token>`.
2. The web frontend's `/login` page reads `?token=` and calls `POST /api/v1/auth/exchange`.
3. The backend redeems the token exactly once (`WebUseCase.ExchangeLoginToken`) and issues a
   24-hour JWT (`internal/adapters/auth`, HMAC-SHA256, secret from `JWT_SECRET`), whose `sub`
   claim is the user's `telegram_id` and whose `user_id` claim is the internal `users.id`.
4. Every subsequent request must send the JWT as an HTTP `Authorization` header using the
   standard `Bearer` scheme. `<img>`/`<video>` tags that
   can't set custom headers may instead append `?access_token=<jwt>` to the authenticated media
   endpoints below.

### `POST /api/v1/auth/exchange`

Request: `{ "token": string }` — Response: `{ "access_token": string, "expires_at": string }`.
`401` if the token is invalid, expired, or already used.

### `POST /api/v1/auth/telegram`

Telegram Login Widget sign-in. Request: the widget's signed payload
`{ id, first_name?, last_name?, username?, photo_url?, auth_date, hash }` — Response: same as
`/auth/exchange`. The HMAC-SHA256 `hash` is verified with `TELEGRAM_BOT_TOKEN` and `auth_date` must
be under 1 hour old. `401` if the signature is invalid/expired or the user never started the bot;
`501` if `TELEGRAM_BOT_TOKEN` is not set on the web API. The site's domain must be registered with
BotFather (`/setdomain`).

### Personal API tokens (external providers / scripts)

For server-to-server integrations (Zapier, n8n, cron scripts, webhooks…) a user can mint long-lived
**API tokens** from a web session. Every route in this document except the token-management routes
below accepts either the session JWT or an API token, transparently:

```http
Authorization: Bearer smm_live_<64 hex chars>
```

- The middleware detects the type by prefix: values starting with `smm_live_` are SHA-256 hashed and
  looked up in the `api_tokens` table (`APITokenUseCase.ValidateToken`); anything else is verified as
  the HMAC-SHA256 JWT. Both inject the same `user_id`/`telegram_id` into the request context, so
  ownership checks, credit checks and Telegram notifications (e.g. schedule confirmations) behave
  exactly as for the web session.
- API tokens are **header-only**: sending one via `?access_token=` returns `401`, and media `url`
  fields in responses never embed it (fetch `/api/v1/media/...` with the `Authorization` header).
- Unknown, malformed, revoked or expired tokens, or tokens whose owner was deleted, return `401`.
- `last_used_at` is updated asynchronously (at most once per minute per token).
- Only the SHA-256 hash and a display `prefix` (`smm_live_` + first 8 random hex chars) are stored;
  the raw token cannot be recovered. Each user may hold at most 25 tokens.

#### Token management (`/settings/tokens`, session JWT only)

These routes require the **JWT** from `/auth/exchange`; calling them with an API token returns `403`,
so a leaked token cannot mint or revoke tokens. If the server was started without API token support
they return `501`.

| Method | Path | Body | Response |
| ------ | ---- | ---- | -------- |
| POST   | `/api/v1/settings/tokens` | `{ "name": string (1–100 chars), "expires_at"?: RFC 3339 (future) }` | `201` `{ id, name, prefix, expires_at, last_used_at, created_at, raw_token }` |
| GET    | `/api/v1/settings/tokens` | — | `{ "tokens": [{ id, name, prefix, expires_at, last_used_at, created_at }] }` |
| DELETE | `/api/v1/settings/tokens/{id}` | — | `204`; `404` if unknown or owned by another user |

> ⚠️ **`raw_token` is returned only once**, in the `POST` response (sent with
> `Cache-Control: no-store`). It is never shown again by `GET`; store it securely. To rotate, create
> a new token, switch your integration, then `DELETE` the old one.

## Clients (`/clients` command → sidebar)

| Method | Path                | Body                                                                             | Notes                                  |
| ------ | ------------------- | --------------------------------------------------------------------------------- | --------------------------------------- |
| GET    | `/api/v1/clients`      | —                                                                                 | `{ "clients": Client[] }`               |
| POST   | `/api/v1/clients`      | `{ name, material, goals, platform, language }`                                   | Onboarding wizard submit               |
| GET    | `/api/v1/clients/{id}` | —                                                                                 | `403` if owned by another user         |
| PUT    | `/api/v1/clients/{id}` | same as POST (partial update; blank fields keep existing value)                   |                                          |
| DELETE | `/api/v1/clients/{id}` | —                                                                                 | `204`                                    |


Client objects also include `instagram_connected`, `tiktok_connected`, `linkedin_connected`, and (when known) `tiktok_token_expires_at` / `tiktok_refresh_token_expires_at` / `linkedin_token_expires_at` (RFC 3339), so the UI can show when a connection needs renewing. LinkedIn tokens last ~60 days and cannot be refreshed.

### Social connections (web client profile → **Edit client**)

| Method | Path | Body | Notes |
| ------ | ---- | ---- | ----- |
| GET    | `/api/v1/integrations` | — | `{ contact_email, contact_telegram, tiktok_oauth_enabled, linkedin_oauth_enabled, bot_username }` (from `CONTACT_EMAIL` / `CONTACT_TELEGRAM` / TikTok OAuth config); drives the connection guides |
| PUT    | `/api/v1/clients/{id}/instagram` | `{ account_id, access_token }` | Stores Graph API credentials (numeric account ID + long-lived token) → updated `Client`; `400` on blank/non-numeric ID |
| POST   | `/api/v1/clients/{id}/tiktok/authorize` | — | `{ url }` TikTok Login Kit authorization URL; `501` if `TIKTOK_*` OAuth settings are missing |
| POST   | `/api/v1/clients/{id}/linkedin/authorize` | — | `{ url }` LinkedIn OAuth (OpenID Connect) authorization URL, scopes `openid profile email w_member_social`; `501` if `LINKEDIN_*` OAuth settings are missing |

The web UI redirects the browser to the returned TikTok URL. Web-initiated OAuth `state` is tagged
`web`, so after `GET /oauth/tiktok/callback` stores the `open_id` and tokens the backend redirects
(`303`) to `{WEB_UI_BASE_URL}/?tiktok=connected|failed&client_id={id}`; the UI shows a toast, refreshes
the client and reopens its profile. Telegram-initiated flows keep the HTML confirmation page.
The LinkedIn flow works the same way via `GET /oauth/linkedin/callback`, storing `linkedin_person_urn`,
the access token and `linkedin_token_expires_at`, and redirecting to `{WEB_UI_BASE_URL}/?linkedin=connected|failed&client_id={id}`.
## Content engine (`/create_post` wizard → chat UI)

`POST /api/v1/llm/post-ideas` — `{ client_id, topic, language }` →
`{ "session_id"?: number, "variations": [PostVariation, PostVariation, PostVariation] }`, where
`PostVariation = { caption, caption_instagram, caption_tiktok, caption_linkedin, hashtags: string[], image_prompt, cost_usd? }`.
`caption_instagram` is the long, hashtag-heavy Instagram copy with an engagement prompt; `caption_tiktok`
is a fast hook for on-screen text/voiceover with minimal hashtags; `caption_linkedin` is a professional
post (2-line hook, short paragraphs, 3–5 hashtags, ≤3000 characters); `caption` stays as the generic fallback.
Every successful generation is persisted as a content session (see below); `session_id` identifies it and
is omitted only if persistence failed (the generated variations are still returned).

`POST /api/v1/llm/post-ideas/modify` — `{ client_id, system_prompt, original_text, instructions, language, session_id?, variation_index? }` →
`{ "variation": PostVariation }`. REST equivalent of the bot's `post_modify` callback
(`LLMProvider.ModifyPostIdea`): applies free-text `instructions` to a single previously generated
variation's serialized `original_text` instead of regenerating all 3 from scratch. When `session_id` and
`variation_index` (0–2) are given, the modified variation replaces that one in the persisted session (and
the session's `instructions` are updated); `400` if the index is out of range, `403` if the session belongs
to another user or client, `404` if it does not exist.

### Content sessions (history)

`GET /api/v1/clients/{id}/content-sessions?kind=&limit=20&offset=0` →
`{ sessions: ContentSession[], total, limit, offset }`, newest first, where
`ContentSession = { id, client_id, kind: "post_ideas" | "newsjack" | "roast" | "bulk_plan" | "standalone_media", topic, instructions, language, status: "active" | "completed", variations: PostVariation[], metadata: object, created_at, updated_at }`.
`metadata` holds per-kind payloads that do not fit the variations array: roast sessions carry
`{ critique, draft_text, image_data_url? | image_attached?, cost_usd? }`, and post-ideas/newsjack
sessions accumulate an `alternates` array of variants replaced by `post_modify` (newest last, max 20).
`limit` defaults to 20 (max 100); `kind` restricts the result to one flow; `status` becomes
`completed` once a variation is saved as a post draft.
`400` on a negative/non-numeric `limit`/`offset`, `403`/`404` as for other client-owned resources.

`GET /api/v1/clients/{id}/content-sessions/{sessionID}` →
`{ ContentSession }`. The list is paginated, so this is how a client opens a session older than the
newest page (the web app's **Resume**). `404` for an unknown id, `403` when the session belongs to
another client.

### ⚡ Newsjack (instant trend adapter)

`POST /api/v1/llm/newsjack-ideas` — `{ client_id, trend_input, language, model? }` → same
`{ "variations": [PostVariation ×3] }` shape as `post-ideas`. `trend_input` is a trending URL, tweet or
headline (max 4000 chars used). URLs found in it are fetched server-side (public http/https hosts only,
6s timeout, 512 KB HTML cap) and their title/description are appended as context. `400` if `trend_input`
is blank.

### 🔥 Roast My Draft (target audience simulator)

`POST /api/v1/llm/roast` → `{ critique: string, cost_usd?, session_id? }`. The LLM role-plays the client's target
audience and gives harsh, constructive feedback. The critique and the draft input (text and, when ≤ 256 KB,
the image as a base64 data URL) are persisted as a `kind: "roast"` content session returned as `session_id`
(omitted when persistence is unavailable). Accepts either:

- JSON: `{ client_id, draft_text?, image_base64?, language?, model? }` (`image_base64` may be a `data:` URI), or
- `multipart/form-data`: fields `client_id`, `draft_text`, `language`, `model` plus an `image` file.

At least one of text/image is required. Images must be PNG/JPEG/WebP/GIF (detected from bytes) and
≤ 10 MB (`413` otherwise); text is capped at 6000 chars. `language` defaults to the client's language.

### 🗓 One-Click Month (bulk background planning)

`POST /api/v1/posts/bulk-plan` — `{ client_id, theme?, language?, count?, model?, media_type? }` →
`202 Accepted` with a `Location: /api/v1/posts/bulk-plan/{job_id}` header and a `BulkPlanJob` body.
`count` is 10–15 (default 12); `media_type` is `text`, `image` (default) or `video` (the deprecated `with_images: false` still means `text`). The full estimated cost (text batches +
one image — and for `video` an image-to-video clip — per post, markups applied) is checked upfront (`402` if the balance does not cover it), and
credit is re-checked before each image. The job generates concepts in parallel batches, creates a post
draft per concept (with Instagram/TikTok captions), generates and attaches its image, then — when the user
has a Telegram chat and the job queue is enabled — schedules the drafts 48–72 h apart at 10:00 in the
user's timezone (UTC by default), starting the next day.

`GET /api/v1/posts/bulk-plan/{job_id}` — poll (every ~3s) until `status` is `"completed"` or `"failed"`:

```json
{ "job_id": "…", "client_id": 1, "status": "running|completed|failed", "total": 12, "completed": 5,
  "failed": 0, "error": "", "created_at": "…", "updated_at": "…",
  "items": [{ "post_draft_id": 42, "caption": "…", "image_id": 7, "scheduled_at": "…", "error": "" }] }
```

Jobs are kept in memory by the `cmd/webapi` process for 24 h and are only visible to their owner (`404`
otherwise or after a restart; the drafts themselves persist).

## Content plans (🗓 `/plan` wizard → web planner)

The web counterpart of the bot's `/plan` wizard: a small, in-memory planner that lays out
scheduled slots, generates one text variation per slot in LLM batches of three, lets the user edit
captions/formats/keep state and attach media, then saves every kept slot as a scheduled post draft
(optionally generating its image/video first). Plans live only in the `cmd/webapi` process (like
bulk plan jobs) and are lost on restart; saved drafts persist.

`POST /api/v1/content-plans` —
`{ client_id, days, posts_per_day, kind?, theme?, master_plan?, language?, model? }` →
`201 Created` with a `ContentPlan` and a `Location: /api/v1/content-plans/{id}` header.
`days` is 7, 14 or 30; `posts_per_day` is 1, 2 or 3; `kind` is `text` (default `image`) or `video`
and seeds every slot. Slots start the day after creation and use the client's timezone
(`users.timezone`, UTC by default): one post at 12:00, two at 09:00/18:00, three at 09:00/13:00/19:00.
`theme` (≤ 500 chars) and `master_plan` (≤ 2000 chars, optional campaign description) are appended
to each generation topic; `model` picks the LLM.

`ContentPlan = { id, client_id, client_name?, days, posts_per_day, kind, theme?, master_plan?, language, model?, status: "draft" | "saving" | "saved", busy, slots: ContentPlanSlot[], saved, failed, created_at, updated_at }`
and

`ContentPlanSlot = { index, scheduled_at, kind, generated, keep, caption, caption_instagram?, caption_tiktok?, caption_linkedin?, hashtags, image_prompt?, cost_usd?, post_draft_id?, image_id?, video_id?, error?, media_ready, uploaded_media, uploaded_image, uploaded_video }`.

- `GET /api/v1/content-plans` → `{ plans: ContentPlan[] }` (newest first, current user only).
- `GET /api/v1/content-plans/{id}` — poll while `busy` is true (`404` if unknown/after a restart).
- `PATCH /api/v1/content-plans/{id}/slots/{index}` — `{ caption?, kind?, keep? }`. A hand-written
  `caption` clears the platform variants (so publishing falls back to it everywhere) and marks the
  slot generated+kept. `kind` re-runs the same validation as creation.
- `POST /api/v1/content-plans/{id}/generate` — `{ slot_indexes?: number[] }` (omitted = every
  ungenerated slot). Synchronously fills slots with LLM variations in groups of three; each group
  checks credit first (`402`), so a long plan can be generated incrementally by polling `busy`.
- `POST /api/v1/content-plans/{id}/slots/{index}/media` — attach the slot's own media, exactly like
  `POST /posts/{id}/media` (multipart `file`, or JSON `{ file_base64 }`; image or video, ≤ 50 MB).
  Uploaded media is used as-is on save instead of generating anything; it also flips a `text` slot to
  `image` (or the slot to `video`). The response is the updated `ContentPlan`.
- `POST /api/v1/content-plans/{id}/save` — `{ with_media? }` (default `true`) creates a post draft
  for every generated, kept slot scheduled in the future, attaches media, and schedules it (creating
  the `publish_post` job when the queue is configured). `with_media: true` generates an image (and,
  for `video` slots, an image-to-video clip) for slots without uploaded media; each media generation
  checks credit and a failure only fails that slot. → `200 { plan, saved, failed }`; per-slot
  problems are reported in `slots[].error`. `422` if scheduling is not configured (no job queue);
  `404` for unknown plans; `400` while a save is already running.

## Post drafts (📄 View Posts)

| Method | Path                         | Body                                                                 |
| ------ | ---------------------------- | --------------------------------------------------------------------- |
| GET    | `/api/v1/posts?client_id=`   | `{ "posts": PostDraft[] }`                                            |
| POST   | `/api/v1/posts`               | `{ client_id, session_id?, variation_index, caption, caption_instagram?, caption_tiktok?, caption_linkedin?, hashtags, image_prompt }` |
| GET    | `/api/v1/posts/{id}`          | —                                                                      |
| PUT    | `/api/v1/posts/{id}`          | `{ caption, caption_instagram?, caption_tiktok?, caption_linkedin?, hashtags? }` → updated `PostDraft` |
| DELETE | `/api/v1/posts/{id}`          | `204`                                                                  |
| POST   | `/api/v1/posts/{id}/publish`  | `{ "platform": "instagram" \| "tiktok" \| "linkedin" }` → `{ "media_id": string }`   |
| POST   | `/api/v1/posts/{id}/schedule` | `{ "scheduled_at": ISO8601 }` → `204`                                  |
| POST   | `/api/v1/posts/{id}/media`    | upload your own image/video (see below) → `201`                         |
| POST   | `/api/v1/posts/{id}/media/regenerate` | `{ model? }` → `202` with a `GeneratedImage`                    |
| POST   | `/api/v1/posts/{id}/text/rewrite` | `{ instructions, model? }` → updated `PostDraft`                 |

Publish/schedule error states (identical for JWT and API-token callers):

- `422` — the client has no credentials for the target platform (publish: `platform`; schedule:
  Instagram, or TikTok/LinkedIn for clients connected only to those), the draft has no saved image/video attached
  (immediate TikTok publishing needs a video; LinkedIn accepts text-only posts), or publishing/scheduling is not enabled on
  the server (no object storage / job queue).
- `400` — `scheduled_at` missing / not in the future. (An unrecognized `platform` falls back to `instagram`.)
- `409` — the draft is already published.
- `403` / `404` — draft owned by another user / not found.

Scheduling validates credentials and media up front, so external callers get the error immediately
instead of a failed background job. `DELETE /api/v1/posts/{id}` also removes the draft's attached
generated images/videos (rows and files), mirroring the bot's delete action.

`POST /api/v1/posts/{id}/media` — REST equivalent of sending a photo/video to the bot after a draft is
created. Accepts `multipart/form-data` with a single `file` field, or JSON `{ "file_base64": string }`
(`data:` URIs OK). The type is detected from the bytes: PNG/JPEG/WebP/GIF are stored as images, MP4/WebM
as videos (`400` otherwise; `413` above 50 MB). The media is attached to the draft immediately
(`status: "saved"`, `provider: "user_upload"`, free) → `201 { "kind": "image"|"video", "image"|"video": … }`.

Post drafts include `caption_instagram`, `caption_tiktok` and `caption_linkedin`. Publishing (immediate or scheduled) picks
the caption for the target platform and falls back to the generic `caption` when it is empty.

### Editing a saved draft (✏️ → web post editor)

- `PUT /api/v1/posts/{id}` overwrites the draft's captions and hashtags (the bot's "write my own
  text" action). At least one of `caption`/`caption_instagram`/`caption_tiktok`/`caption_linkedin`
  must be non-empty (`400`). Returns the updated draft. Published drafts are immutable (`409`).
- `POST /api/v1/posts/{id}/text/rewrite` applies free-text `instructions` with the client's LLM
  (`LLMProvider.ModifyPostIdea`, the bot's "✏️ Rewrite with AI"), records the text usage and returns
  the updated draft. `model` overrides the draft's original text provider; the markup-applied cost is
  checked first (`402`). Blank instructions → `400`; published → `409`.
- `POST /api/v1/posts/{id}/media/regenerate` starts a fresh image generation from the draft's
  `image_prompt` (falling back to its caption), replacing the draft's current image and video assets
  once it succeeds → `202 Accepted` with a `GeneratedImage` in `status: "generating"`; poll
  `GET /api/v1/images/{id}` until `"saved"`. `model` selects an image provider; `402` when the
  balance is short; `409` when the draft is published.

## Images (🎨 Generate Image)

`POST /api/v1/images` — `{ client_id, prompt, variation_index, language, model?, standalone? }` → `202 Accepted` with a
`GeneratedImage` row in `status: "generating"`. Poll `GET /api/v1/images/{id}` (recommended every
~3s) until `status` becomes `"cached"` (ready to preview; `POST /images/{id}/keep` then moves it to `"saved"`) or `"failed"`; `url` is populated only once cached,
pointing at the authenticated `GET /api/v1/media/images/{id}` endpoint. With `standalone: true`
(the bot's 🎨 standalone wizard) the image is detached from any post variation
(`variation_index: -1`, `post_draft_id` omitted) and finishes in `"saved"` directly. Generated media
carries its `prompt` and `variation_index`, so detached images can later be kept on their own.

- `GET /api/v1/usage` → `{ total_usd, by_kind, periods: { day, week, month, total } }` where each period is
  `{ total_usd, by_kind: [{ kind: "text"|"image"|"video", count, cost_usd }] }`. Periods are UTC calendar
  day / ISO week (Monday) / month; computed from the append-only `usage_events` ledger.
- `GET /api/v1/pricing-matrix` → `{ text, image, video }` model lists with `provider`, `label`, `markup_percent`,
  `estimated_cost_usd` (video entries add `price_per_second_usd`, `per_input_image_usd`, duration bounds).
- `POST /api/v1/llm/post-ideas`, `/llm/post-ideas/modify`, `/images`, `/videos` accept an optional `model`
  (or `provider`); `/videos` also accepts `duration_seconds` (5–30, step 5). Unknown values return 400 and
  insufficient credit is checked against the markup-applied estimate before generation.
- `GET /api/v1/posts?client_id=` returns each post with nested `images` and `videos`.
- `GET /api/v1/referral` → link, stats, per-model earnings and available balance;
  `POST /api/v1/referral/redeem` `{ amount_usd }` (≤0 = all) moves earnings into credit.
- `GET /api/v1/me` → `{ id, telegram_id, username, first_name, is_admin, credit_balance_usd, timezone, preferred_language }`
  (`timezone` defaults to `"UTC"`; `preferred_language` is one of `en`, `es`, `ru`, `de`).
- `GET /api/v1/settings/options` → `{ timezones: [{ id, label }], languages: [{ code, name }] }`
- `PUT /api/v1/me/settings` — `{ timezone?, preferred_language? }` (at least one; IANA timezone, supported
  language code) → updated `/me` body. Shared with the bot: the timezone drives scheduling and the
  language is the one used by Telegram replies and the web UI.

## Credits & admin

New users start with `$0` credit and cannot generate text, images or videos (`402 Payment Required`,
Telegram: a "not enough credit" reply). Each recorded usage event debits `users.credit_balance_usd` in the same
transaction. A generation is allowed only if the balance covers its estimated cost.

Admins are users listed in `ADMIN_TELEGRAM_IDS` (comma-separated Telegram IDs) or with `users.role = 'admin'`.

- `GET /api/v1/admin/users?q=&page=&page_size=` → `{ users: [{ id, telegram_id, username, first_name, role, credit_balance_usd, spent_usd }], total, page, page_size }`
  (`q` = case-insensitive username/first-name prefix or exact user/Telegram ID; `page_size` max 100)
- `PUT /api/v1/admin/users/{id}/credit` — `{ "credit_usd": 10.5 }` sets the user's remaining credit → `204`

Non-admins get `403`.

### Buying credits (web → Telegram Stars)

The web UI never takes payments itself. The sidebar's **Top up** link and **More → Buy credits** open
`/credits`, which explains the credit system and deep-links to the bot with
`tg://resolve?domain=${NEXT_PUBLIC_TELEGRAM_BOT_USERNAME}&start=buy_credits` (plus an
`https://t.me/<bot>?start=buy_credits` fallback). The bot handles the `buy_credits` `/start` payload by
sending the Telegram Stars top-up options; the balance on `/credits` refreshes when the tab regains focus.

- `GET /api/v1/images?client_id=` → `{ "images": GeneratedImage[] }`
- `POST /api/v1/images/edit` — REST equivalent of the bot's photo-edit / generate-from-photos flow.
  `multipart/form-data` with `client_id`, `prompt`, optional `language`/`model` and 1–5 repeated `image`
  files, or JSON `{ client_id, prompt, images_base64: string[], language?, model? }`. Images must be
  PNG/JPEG/WebP/GIF, ≤ 10 MB each (`413`). Credit is checked like `/images`; → `202 Accepted` with a
  `GeneratedImage` in `status: "generating"` — poll `GET /api/v1/images/{id}` and keep it as usual.
- `POST /api/v1/images/{id}/keep` — `{ "post_draft_id"?: number }` → `204`. Omit it (or send `0`) to
  attach the image to its own draft — the one it already belongs to, or a fresh draft created from the
  image prompt for standalone media (the bot's keepImage semantics). An explicit id must belong to the
  caller.
- `POST /api/v1/images/{id}/discard` → `204`

## Videos (🎬 Generate Video)

Same async/poll contract as images, but generation can take up to ~3 minutes (fal.ai's Wan 2.5
queue API has no webhook), so poll less aggressively (every ~5s).

- `POST /api/v1/videos` — `{ image_id, language }` for image-to-video, or
  `{ client_id, prompt?, negative_prompt?, duration_seconds?, model?, standalone?, source_base64?,
  source_type? }` to start from an uploaded source. `multipart/form-data` accepts the same fields plus
  a `source` (or `file`) image/video; videos are reduced to their last frame (ffmpeg). `source_type`
  is `image` (default) or `video`. Standalone videos are detached from post variations
  (`variation_index: -1`) and finish in `"cached"` like regular clips. → `202 Accepted`
- `GET /api/v1/videos?client_id=` → `{ "videos": GeneratedVideo[] }`
- `GET /api/v1/videos/{id}` — poll until `status` is `"completed"`/`"failed"`
- `POST /api/v1/videos/{id}/keep` — `{ "post_draft_id"?: number }` → `204`; omit it (or send `0`) to
  attach to the video's own draft or create one from its prompt (bot keepVideo semantics)
- `POST /api/v1/videos/{id}/discard` → `204`

## Video Studio (🎬 Captions & Shorts)

Long-form uploads that are transcribed on-device (whisper.cpp), translated with the configured LLM
into English, Spanish, Russian and German, and cut into vertical shorts. Processing runs
in a background River `video` queue (one worker), so the upload returns immediately and the client
polls until `status` is `"ready"` or `"failed"`.

**Shorts options** (both optional, chosen when the upload starts and returned as
`shorts_options: { length, count }`):

| Field | Values | Meaning |
| - | - | - |
| `shorts_length` | `auto` (default), `under_30s` (12–30 s), `30s_1m` (30–60 s), `1m_2m` (62–120 s), `2m_3m` (122–180 s) | Target length range of every short. `1m_2m` clears TikTok's > 1 min Creator Rewards rule. `auto` picks 18–60 s per moment. |
| `shorts_count` | `0` (auto, default) or `1`–`5` | Number of shorts. Auto cuts about one per 90 s of source (max 5). Fewer are returned when the video is too short to fit that many non-overlapping clips of the chosen length. |

Unknown values return `400`. Moments are chosen from speech and from an audio-loudness / motion /
scene-cut activity curve, so videos with little narration still get their most intense moments. A
cheap vision model (`VIDEO_VISION_PROVIDER`/`VIDEO_VISION_MODEL`) ranks per-candidate frame grids.

- `POST /api/v1/video-projects?client_id=&shorts_length=&shorts_count=` — `multipart/form-data` with
  a `file` (MP4, MOV, M4V, WEBM, MKV, AVI or MPEG); every query parameter is optional. Limited to `VIDEO_MAX_UPLOAD_MB` (1 GB by default);
  larger uploads return `413` (immediately when `Content-Length` is already too big). → `202
  Accepted` with `{ "project": VideoProject }` in `status: "queued"`. `408` if the body stops
  arriving for 60 s, `429` when 2 projects are already queued/processing, `501` when the server has
  no video toolchain configured. One request carries the whole file, so prefer the resumable flow
  below for anything over a few MB.

### Resumable (chunked) uploads

The web app uploads this way, because a single large request does not survive every proxy (the
Next.js `/api/v1` rewrite forwards at most 10 MB of a request body). Each chunk is a separate,
retryable request of at most 8 MiB.

- `POST /api/v1/video-uploads` — `{ "filename", "size_bytes", "client_id"?, "shorts_length"?,
  "shorts_count"? }` → `201` `VideoUpload` `{ id, client_id, filename, size_bytes, received_bytes,
  chunk_size_bytes, created_at, updated_at, complete, progress, shorts_options }`. Size (`413`),
  client ownership (`403`), shorts options (`400`) and the processing limit (`429`) are checked here,
  before any data is sent.
- `PATCH /api/v1/video-uploads/{id}?offset=N` — raw `application/octet-stream` body of at most
  `chunk_size_bytes` → `200` `VideoUpload`. `offset` may rewind (re-sending a chunk whose response
  was lost replaces everything from there) but not skip past `received_bytes` (`409`). A failed
  chunk, a chunk too large (`413`) or one that stalls for 60 s (`408`) is discarded entirely; a
  concurrent write to the same upload gets `409`. Resume from `received_bytes`.
- `GET /api/v1/video-uploads/{id}` → `VideoUpload` (use `received_bytes` to resume).
- `POST /api/v1/video-uploads/{id}/complete` → `202` `{ "project": VideoProject }`, like the
  multipart POST. `409` until every byte has arrived; on `429` the upload is kept for a later retry.
- `DELETE /api/v1/video-uploads/{id}` → `204`.

Another user's upload returns `404`. A user keeps at most 3 unfinished uploads (starting a fourth
discards the oldest), and uploads without new data for 24 h are deleted.

### Projects

- `GET /api/v1/video-projects?client_id=&limit=&offset=` → `{ "projects": VideoProject[],
  "total": number }`, newest first. List responses omit `transcript`/`segments`.
- `GET /api/v1/video-projects/{id}` — poll every ~5 s until `status` is `"ready"`/`"failed"`; the
  full transcript and timed `segments` are included.
- `PATCH /api/v1/video-projects/{id}` — `{ "title" }` (max 140 chars) → updated `VideoProject`.
- `DELETE /api/v1/video-projects/{id}` → `204`; removes the row and every generated file.
- `POST /api/v1/video-projects/{id}/shorts/{index}/renders` — `{ "language": "es" }` burns that
  language's captions into the short and returns the updated project with a new `renders[]` entry.
  The result is cached, so repeat requests are cheap.
- `GET /api/v1/media/video-projects/{id}/{kind}` — streams `source`, `preview` (captioned excerpt),
  `subtitled` (full MP4 with four selectable mov_text subtitle tracks), `poster`, `contact`
  (contact sheet), `caption-srt`/`caption-vtt` (`?lang=`), `short`/`short-poster` (`?index=`) or
  `short-render` (`?lang=&index=`). Add `download=1` to force an attachment.

Each ready project carries one `captions` entry per language with `srt_url`/`vtt_url`, an `analysis`
summary/hook/tags, `assets` URLs, `shorts_options`, and `shorts` with `start`/`end`, `title`, `hook`,
`reason`, `score`, `overlay_title`, `overlay_titles` (per caption language), `video_url`,
`poster_url` and cached `renders`. Shorts are 9:16 with the source-language captions burned in, and
open with `overlay_title` shown for ~3.5 s at the top in the same caption style. Language renders
use that language's overlay title. If a translation fails, that track falls back to the source text and the reason
is reported in `translation_errors`.

## Authenticated media streaming

`GET /api/v1/media/images/{id}` / `GET /api/v1/media/videos/{id}` /
`GET /api/v1/media/video-projects/{id}/{kind}` stream the generated file bytes with the correct
`Content-Type`, gated by the same ownership check as every other endpoint (accepts the
`Authorization` header with a JWT or API token, or — JWT only — an `?access_token=` query
parameter). Range requests are supported, so video assets can be scrubbed by the browser.

## Errors

Every error response is `{ "error": string }` with an appropriate status code: `400` (bad
request), `401` (missing/invalid/expired/revoked token), `402` (insufficient credit), `403` (resource
owned by another user, or an API token used on a session-only route), `404` (not found), `409` (post
already published), `413` (upload too large), `422` (e.g. publishing/scheduling without configured
credentials/media), `501` (feature not configured on the server), `500` (unexpected).

## Bot ↔ REST parity

Everything the Telegram bot can do (see [`ENDPOINTS.md`](./ENDPOINTS.md)) is reachable over REST with
an API token: clients and social connections, post ideas / modify / ⚡ newsjack / 🔥 roast / 🗓 bulk
plan and the interactive content planner, drafts (including text edits, AI rewrites and media
regeneration), image generation + photo edits, standalone images, video generation (image-to-video
or from an uploaded image/video), Video Studio uploads with multi-language captions and extracted
shorts, own-media uploads, keep/discard, publishing and scheduling, usage/pricing/referral and
settings. Telegram-only flows are payments (Telegram Stars, see *Buying
credits*) and the `/weblogin` login link itself. Items listed only in `ROADMAP.md` (reels, stories,
competitors, analytics) are not implemented in the bot yet and therefore have no REST routes.

## Web UI crawling (robots.txt & sitemap.xml)

The Next.js frontend serves `/robots.txt` and `/sitemap.xml` (`web/src/app/robots.ts`, `web/src/app/sitemap.ts`). Both are generated at request time using `WEB_UI_BASE_URL` as the public origin (falls back to `NEXT_PUBLIC_SITE_URL`, then `https://agentic-smm.duckdns.org`). Public pages (`/login`, every `/docs/*` MDX page from `web/content/docs`, `/terms`, `/privacy`) are listed; `/docs`, `/openapi.json`, `/llms.txt` and `/llms-full.txt` are explicitly allowed; authenticated pages (`/admin`, `/gallery`, `/usage`, `/credits`, `/settings`, `/referral`) and `/api/` are disallowed. Docs pages also emit canonical/Open Graph/Twitter metadata and `WebAPI` + `TechArticle` JSON-LD. Make sure your reverse proxy forwards these paths to Next.js (the default `location /` does).

## Troubleshooting web login

If `/weblogin` replies "Web UI login isn't configured yet", the **bot** process has an empty `WEB_UI_BASE_URL` (the web UI service having it is not enough). Check the bot's logs for `weblogin: not configured ...` and the startup line `web login links will use base URL ...`, confirm `Environment="WEB_UI_BASE_URL=..."` in the bot's systemd unit, then `systemctl daemon-reload && systemctl restart` the bot.
