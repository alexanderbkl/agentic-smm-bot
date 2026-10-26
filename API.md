# Web REST API

This document catalogs the REST API that backs the Next.js web frontend under [`web/`](./web),
served by the [`cmd/webapi`](./cmd/webapi) binary via [`internal/adapters/httpapi`](./internal/adapters/httpapi).
It exposes the same business rules as the Telegram bot (see [`ENDPOINTS.md`](./ENDPOINTS.md)),
implemented by [`internal/application/web_usecase.go`](./internal/application/web_usecase.go)
(`WebUseCase`), a driving adapter parallel to `BotUseCase` that reuses the same
`internal/ports` interfaces/`internal/adapters/postgres` repositories.

> **Maintenance rule:** whenever a route, request/response shape, or status code is added,
> renamed, or changed in `internal/adapters/httpapi`, this file must be updated in the same
> change. See the note in `README.md`.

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

## Clients (`/clients` command → sidebar)

| Method | Path                | Body                                                                             | Notes                                  |
| ------ | ------------------- | --------------------------------------------------------------------------------- | --------------------------------------- |
| GET    | `/api/v1/clients`      | —                                                                                 | `{ "clients": Client[] }`               |
| POST   | `/api/v1/clients`      | `{ name, material, goals, platform, language }`                                   | Onboarding wizard submit               |
| GET    | `/api/v1/clients/{id}` | —                                                                                 | `403` if owned by another user         |
| PUT    | `/api/v1/clients/{id}` | same as POST (partial update; blank fields keep existing value)                   |                                          |
| DELETE | `/api/v1/clients/{id}` | —                                                                                 | `204`                                    |


Client objects also include `instagram_connected`, `tiktok_connected`, and (when known) `tiktok_token_expires_at` / `tiktok_refresh_token_expires_at` (RFC 3339), so the UI can show when a TikTok connection needs renewing.
## Content engine (`/create_post` wizard → chat UI)

`POST /api/v1/llm/post-ideas` — `{ client_id, topic, language }` →
`{ "variations": [PostVariation, PostVariation, PostVariation] }`, where
`PostVariation = { caption, hashtags: string[], image_prompt }`.

`POST /api/v1/llm/post-ideas/modify` — `{ client_id, system_prompt, original_text, instructions, language }` →
`{ "variation": PostVariation }`. REST equivalent of the bot's `post_modify` callback
(`LLMProvider.ModifyPostIdea`): applies free-text `instructions` to a single previously generated
variation's serialized `original_text` instead of regenerating all 3 from scratch.

## Post drafts (📄 View Posts)

| Method | Path                         | Body                                                                 |
| ------ | ---------------------------- | --------------------------------------------------------------------- |
| GET    | `/api/v1/posts?client_id=`   | `{ "posts": PostDraft[] }`                                            |
| POST   | `/api/v1/posts`               | `{ client_id, variation_index, caption, hashtags, image_prompt }`      |
| GET    | `/api/v1/posts/{id}`          | —                                                                      |
| DELETE | `/api/v1/posts/{id}`          | `204`                                                                  |
| POST   | `/api/v1/posts/{id}/publish`  | `{ "platform": "instagram" \| "tiktok" }` → `{ "media_id": string }`   |
| POST   | `/api/v1/posts/{id}/schedule` | `{ "scheduled_at": ISO8601 }` → `204`                                  |

## Images (🎨 Generate Image)

`POST /api/v1/images` — `{ client_id, prompt, variation_index, language }` → `202 Accepted` with a
`GeneratedImage` row in `status: "generating"`. Poll `GET /api/v1/images/{id}` (recommended every
~3s) until `status` becomes `"cached"` (ready to preview; `POST /images/{id}/keep` then moves it to `"saved"`) or `"failed"`; `url` is populated only once cached,
pointing at the authenticated `GET /api/v1/media/images/{id}` endpoint.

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
- `GET /api/v1/me` → `{ id, telegram_id, username, first_name, is_admin, credit_balance_usd }`

## Credits & admin

New users start with `$0` credit and cannot generate text, images or videos (`402 Payment Required`,
Telegram: a "not enough credit" reply). Each recorded usage event debits `users.credit_balance_usd` in the same
transaction. A generation is allowed only if the balance covers its estimated cost.

Admins are users listed in `ADMIN_TELEGRAM_IDS` (comma-separated Telegram IDs) or with `users.role = 'admin'`.

- `GET /api/v1/admin/users?q=&page=&page_size=` → `{ users: [{ id, telegram_id, username, first_name, role, credit_balance_usd, spent_usd }], total, page, page_size }`
  (`q` = case-insensitive username/first-name prefix or exact user/Telegram ID; `page_size` max 100)
- `PUT /api/v1/admin/users/{id}/credit` — `{ "credit_usd": 10.5 }` sets the user's remaining credit → `204`

Non-admins get `403`.

- `GET /api/v1/images?client_id=` → `{ "images": GeneratedImage[] }`
- `POST /api/v1/images/{id}/keep` — `{ "post_draft_id": number }` → `204`
- `POST /api/v1/images/{id}/discard` → `204`

## Videos (🎬 Generate Video)

Same async/poll contract as images, but generation can take up to ~3 minutes (fal.ai's Wan 2.5
queue API has no webhook), so poll less aggressively (every ~5s).

- `POST /api/v1/videos` — `{ image_id, language }` → `202 Accepted`
- `GET /api/v1/videos?client_id=` → `{ "videos": GeneratedVideo[] }`
- `GET /api/v1/videos/{id}` — poll until `status` is `"completed"`/`"failed"`
- `POST /api/v1/videos/{id}/keep` — `{ "post_draft_id": number }` → `204`
- `POST /api/v1/videos/{id}/discard` → `204`

## Authenticated media streaming

`GET /api/v1/media/images/{id}` / `GET /api/v1/media/videos/{id}` stream the generated file bytes
with the correct `Content-Type`, gated by the same JWT ownership check as every other endpoint
(accepts either the `Authorization` header or an `?access_token=` query parameter).

## Errors

Every error response is `{ "error": string }` with an appropriate status code: `400` (bad
request), `401` (missing/invalid/expired token), `403` (resource owned by another user), `404`
(not found), `422` (e.g. publishing without configured credentials/media), `500` (unexpected).

## Web UI crawling (robots.txt & sitemap.xml)

The Next.js frontend serves `/robots.txt` and `/sitemap.xml` (`web/src/app/robots.ts`, `web/src/app/sitemap.ts`). Both are generated at request time using `WEB_UI_BASE_URL` as the public origin (falls back to `NEXT_PUBLIC_SITE_URL`, then `https://agentic-smm.duckdns.org`). Public pages (`/login`, `/docs/*`, `/terms`, `/privacy`) are listed and allowed; authenticated pages (`/admin`, `/gallery`, `/usage`) are disallowed. Make sure your reverse proxy forwards these paths to Next.js (the default `location /` does).

## Troubleshooting web login

If `/weblogin` replies "Web UI login isn't configured yet", the **bot** process has an empty `WEB_UI_BASE_URL` (the web UI service having it is not enough). Check the bot's logs for `weblogin: not configured ...` and the startup line `web login links will use base URL ...`, confirm `Environment="WEB_UI_BASE_URL=..."` in the bot's systemd unit, then `systemctl daemon-reload && systemctl restart` the bot.
