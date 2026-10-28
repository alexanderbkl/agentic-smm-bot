# agentic-smm-bot

Golang boilerplate for a Telegram SMM bot built with hexagonal architecture.

## Includes

- Telegram bot entrypoint (`cmd/bot`)
- PostgreSQL connection boilerplate with GORM (`internal/adapters/postgres`)
- Database-first GORM Gen generator (`make gen` via isolated `tools/gen` module)
- SQL migration boilerplate (`database/migrations`)
- SQL seed boilerplate (`database/seeds`)
- Environment config with `.env` and `.env.example`
- Multi-language support (English, Spanish, Russian, German) via `internal/infrastructure/i18n`, with each user's language preference stored in the `users.preferred_language` column and switchable at any time via the `/language` command or the "🌐 Language" menu button
- TikTok publishing via the Content Posting API with an OAuth (Login Kit) connect flow: **🔗 Connect TikTok** sends an authorization link, `cmd/webapi` handles the callback and tokens are refreshed automatically (see `TIKTOK_CONNECTION.md`)
- Instagram publishing via Meta's Graph API (`internal/adapters/publisher/instagram.go`): connect a client's account/access token with the **🔗 Connect Instagram** button, then publish a saved post's image with **🚀 Publish to Instagram**
- Creative tools (Telegram client menu + web content engine): **⚡ Newsjack** turns a trending URL/tweet/headline into on-brand posts, **🔥 Roast My Draft** critiques draft text or images as the client's target audience, and **🗓 One-Click Month** generates 10–15 posts with images in the background and auto-schedules them 2–3 days apart in the user's timezone
- Omni-channel captions: each post carries Instagram- and TikTok-specific copy (`caption_instagram`, `caption_tiktok`), and publishers use the one for their platform
- Web UI settings page for timezone and interface language (English, Spanish, Russian, German), shared with the bot
- Public web pages (no login): `/docs` (+ `/docs/telegram`, `/docs/web`), `/terms` and `/privacy` (the Terms/Privacy URLs required by TikTok's app audit); `/login` links to the Telegram bot (`NEXT_PUBLIC_TELEGRAM_BOT_USERNAME`, default `agentic_smm_bot`)
- Web REST API (`cmd/webapi`, `internal/adapters/httpapi`) backing a Next.js web frontend (`web/`): JWT-authenticated, reusing the same business rules (`internal/application/web_usecase.go`) as the Telegram bot. Log in to the web UI via the bot's **🌐 Web UI Login** button/`/weblogin` command, which mints a one-time login link. External integrations can call the same API with personal `smm_live_…` API tokens created via `/api/v1/settings/tokens` (see `API.md`).

## Documentation

- [`INSTAGRAM_CONNECTION.md`](./INSTAGRAM_CONNECTION.md) — how to get the Instagram account ID and long-lived token the bot asks for.
- [`TIKTOK_CONNECTION.md`](./TIKTOK_CONNECTION.md) — what TikTok's `open_id` is, how to obtain it and an access token from your client key/secret, and the remaining backend work (OAuth callback, token refresh).
- [`ENDPOINTS.md`](./ENDPOINTS.md) — a full reference of every currently implemented Telegram command, menu button, callback action, and wizard step, with their outcomes and nested options.
- [`API.md`](./API.md) — a full reference of the REST API backing the web frontend (`web/`).
- [`ROADMAP.md`](./ROADMAP.md) — the planned command map and architecture, showing which items are already implemented and which are still upcoming.

> **Keep these in sync:** whenever a Telegram bot command, menu button, or callback action is added, renamed, or changed, update `ENDPOINTS.md` accordingly in the same change. Whenever a REST route/shape changes, update `API.md`. Likewise, whenever an item in `ROADMAP.md` is completed, update its checkbox and mark it as implemented (e.g. `— [x] Implemented`) in the same change.

## Make targets

- `make deps` - install/update Go module dependencies
- `make gen` - run GORM Gen with database-first introspection
- `GEN_DATABASE_URL=... make gen` - optionally use a generation-specific database URL instead of `DATABASE_URL`
- `make run` - run Telegram bot
- `make run-webapi` - run the web REST API server (`JWT_SECRET` required; see `API.md`)
- `make test` - run tests
- `make migration-new NAME=create_users_table` - create the next sequential migration pair and a matching seed file
- `make migration-up` - apply migrations (`DATABASE_URL` required)
- `make migration-down` - rollback one migration (`DATABASE_URL` required)
- `make seed` - run SQL seed file (`DATABASE_URL` required)

## Creating migrations

Use `make migration-new NAME=add_users_table` to create:

- `database/migrations/00000N_add_users_table.up.sql`
- `database/migrations/00000N_add_users_table.down.sql`
- `database/seeds/00000N_seed_add_users_table.sql`

The `NAME` value is normalized to lowercase snake case. The numeric prefix is the next shared six-digit sequence across both migrations and seeds.
