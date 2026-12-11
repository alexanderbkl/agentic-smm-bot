<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/logo-dark.png">
    <img alt="Agentic SMM" src="docs/logo-light.png" width="420">
  </picture>
</p>

<p align="center">
  <a href="https://github.com/alexanderbkl/agentic-smm-bot/blob/main/LICENSE"><img alt="License: AGPL-3.0" src="https://img.shields.io/badge/license-AGPL--3.0-0d7f63"></a>
  <img alt="Go 1.24" src="https://img.shields.io/badge/Go-1.24-00ADD8?logo=go&logoColor=white">
  <img alt="Next.js 16" src="https://img.shields.io/badge/Next.js-16-000000?logo=nextdotjs&logoColor=white">
  <img alt="PostgreSQL" src="https://img.shields.io/badge/PostgreSQL-4169E1?logo=postgresql&logoColor=white">
  <img alt="Telegram bot" src="https://img.shields.io/badge/Telegram-bot-26A5E4?logo=telegram&logoColor=white">
</p>

<h3 align="center">Your social media, on autopilot — from a Telegram chat.</h3>

<p align="center">
  Describe your brand once. Get post ideas, images and video, including captioned
  shorts cut from your long recordings — then publish to Instagram, TikTok and LinkedIn.
  <br><br>
  <a href="https://autosmm.app"><strong>Try it →</strong></a>
  &nbsp;·&nbsp;
  <a href="https://t.me/AgenticSMMBot"><strong>Telegram bot</strong></a>
  &nbsp;·&nbsp;
  <a href="https://autosmm.app/docs"><strong>Docs</strong></a>
  &nbsp;·&nbsp;
  <a href="#quick-start-self-host"><strong>Self-host</strong></a>
</p>

<br>

<p align="center">
  <a href="https://autosmm.app">
    <img alt="Agentic SMM landing page" src="docs/screenshots/landing.png" width="880">
  </a>
</p>

## What this is

An open-source AI social media manager that lives where you already talk: Telegram.
You describe a brand in one line, and it writes the posts, makes the images and video,
and publishes them on a schedule. There is also a full web app for the same account.

Most social schedulers ask you to fill a calendar. This one asks what your brand is
and does the rest — which makes it useful for the people who never had time for a
scheduler in the first place: solo founders, small agencies, anyone running five
accounts from a phone.

- **Agentic, not a form.** One line about the brand is enough to produce a month of content.
- **Media, not just text.** Images, image-to-video, and long recordings cut into captioned vertical shorts.
- **Telegram-native.** No install, no dashboard to learn. The bot *is* the interface; the web app is there when you want a bigger screen.

## Features

| | |
|---|---|
| 🧠 **One-line onboarding** | Describe what you post about. It derives the brand, picks sensible defaults and generates the first post — no five-field form |
| ✍️ **Post generation & bulk** | Three variations per request, or a bare "25" for a batch. Every post carries Instagram-, TikTok- and LinkedIn-specific copy |
| 🎨 **Image generation** | Per-variation images, image editing, and "generate from examples" |
| 🎬 **Video generation** | Image-to-video with scene-aware prompts: a request that changes the scene regenerates the still first |
| ✂️ **Long video → shorts** | Upload a 40-minute recording; it transcribes, captions in four languages, picks the strongest moments from speech plus audio/motion/scene-cut activity, and cuts vertical shorts with a title overlay |
| 🗓 **One-Click Month** | 10–15 posts with images, generated in the background and auto-scheduled 2–3 days apart in your timezone |
| ⚡ **Newsjack** | Drop a trending link, tweet or headline; get on-brand posts about it |
| 🔥 **Roast My Draft** | A critique of your copy or image, written as your target audience |
| 📤 **Publishing** | Instagram (Graph API), TikTok (Content Posting API, direct upload), LinkedIn (text, image or video) |
| 🔁 **Scheduling** | Durable job queue (River) with per-user timezones |
| 🌍 **Four languages** | English, Spanish, Russian, German — bot and web, switchable at any time |
| 🔌 **API for agents** | Personal `smm_live_…` tokens, an OpenAPI 3.1 spec at `/openapi.json`, and `/llms.txt` for AI crawlers |

<p align="center">
  <img alt="Video Studio landing page" src="docs/screenshots/shorts.png" width="430">
  <img alt="Developer docs" src="docs/screenshots/docs.png" width="430">
</p>

## How it works

```
                    ┌──────────────────┐        ┌──────────────────┐
   Telegram  ──────▶│  cmd/bot         │        │  web/ (Next.js)  │◀────── browser
                    │  update dispatch │        │  app, marketing  │
                    └────────┬─────────┘        └────────┬─────────┘
                             │                           │
                             ▼                           ▼
                    ┌──────────────────────────────────────────────┐
                    │  internal/application                        │
                    │  bot use cases · web use cases · billing     │
                    └───────┬───────────────┬──────────────┬───────┘
                            │               │              │
              ┌─────────────▼──┐   ┌────────▼───────┐  ┌───▼──────────────┐
              │ internal/ports │   │ adapters       │  │ internal/domain  │
              │ (interfaces)   │   │ postgres · llm │  │ pure types       │
              └────────────────┘   │ telegram · x   │  └──────────────────┘
                                   │ publisher ·jobs│
                                   └────────────────┘
```

Hexagonal architecture: the application layer never imports an adapter. Every outbound
dependency (LLM, image, video, publisher, queue, storage) is a port with two
implementations — the real one and a test fake — which is why the entire bot
conversation surface is tested without touching a network.

**Stack:** Go 1.24 · PostgreSQL · River (job queue) · Next.js 16 · Tailwind ·
OpenAI / Gemini / DeepSeek for text, fal and xAI for video, Whisper for transcription.

## Quick start (self-host)

> [!IMPORTANT]
> Self-hosting means creating **your own developer apps** for each platform you want
> to publish to. Meta, TikTok and LinkedIn each run an approval process that can take
> days to weeks. Generation, media and scheduling work immediately without them.

**Requirements:** Go 1.24+, Node 22+, PostgreSQL 14+ (developed against 18),
`golang-migrate`, `ffmpeg`, and Python 3.11+ for the video pipeline.

```bash
git clone https://github.com/alexanderbkl/agentic-smm-bot.git
cd agentic-smm-bot

# 1. Configuration
cp .env.example .env
$EDITOR .env                      # TELEGRAM_BOT_TOKEN, DATABASE_URL, and one LLM key

# 2. Database
createdb agentic_smm_bot
export DATABASE_URL="postgres://localhost:5432/agentic_smm_bot?sslmode=disable"
make migration-up

# 3. Run the bot
make run                          # cmd/bot

# 4. Run the API and the web app (separate terminals)
make run-webapi                   # cmd/webapi, listens on WEB_API_PORT
cd web && npm install && npm run dev
```

The minimum for a bot that answers and generates posts is `TELEGRAM_BOT_TOKEN`,
`DATABASE_URL` and one of `OPENAI_API_KEY` / `GEMINI_API_KEY` /
`REFUSELESS_AI_API_KEY`. Publishing, images and video light up as you add the
matching keys.

### Configuration

| Variable | What it enables |
|---|---|
| `TELEGRAM_BOT_TOKEN` | Required. From [@BotFather](https://t.me/BotFather) |
| `DATABASE_URL` | Required. PostgreSQL DSN; migrations read it too |
| `OPENAI_API_KEY` / `GEMINI_API_KEY` / `REFUSELESS_AI_API_KEY` | Text generation — pick one; the DeepSeek-compatible endpoint is the cheapest |
| `FAL_KEY` | Image and video generation |
| `XAI_API_KEY` | Alternative video provider |
| `WHISPER_CLI_PATH`, `VIDEOFORGE_*` | Long-video transcription and shorts |
| `INSTAGRAM_*`, `TIKTOK_*`, `LINKEDIN_*` | Publishing to each platform |
| `WEB_UI_BASE_URL`, `JWT_SECRET` | Web login links and sessions |
| `S3_*` | Object storage for media that must be publicly reachable |

The full list, with comments, is in [`.env.example`](.env.example).

## Hosted vs. self-hosted

|  | **autosmm.app** (hosted) | **Self-hosted** |
|---|---|---|
| Setup | Sign in with Telegram, $1 credit | Clone, configure, migrate |
| Platform apps | Already approved and maintained | You create them and get them approved |
| AI keys | Included in the credit model | You bring your own |
| Cost | Pay-as-you-go, from $2 | Your infrastructure plus your API spend |
| Data | Our servers | Yours; never leaves |
| Source | — | Full code, AGPL-3.0 |

Both run the same code. Nothing is gated behind the hosted version.

## Project status

Young, and actively developed by one person. The sharp edges, honestly:

- **TikTok** publishing is live, but while TikTok reviews the app, posts may land as
  **private** (visible only to you). The bot says so when it happens, and public
  posting turns on by itself once the review clears.
- **Instagram** requires the account to be authorised in the Meta app by whoever runs
  the deployment. The bot files that request for you instead of asking for a token you
  cannot mint.
- **LinkedIn** is the smoothest of the three.
- The API surface is stable enough to build on; the UI is not frozen yet.

Issues and ideas are welcome — see [CONTRIBUTING.md](CONTRIBUTING.md).

## Repository layout

```
cmd/bot           Telegram entrypoint: update dispatch, one ordered queue per chat
cmd/webapi        REST API behind the web app
internal/domain   Pure types and rules, no dependencies
internal/ports    Interfaces the application depends on
internal/application  Use cases: bot conversations, web, billing, publishing
internal/adapters     Postgres, LLM, Telegram, publishers, jobs, video
internal/infrastructure  Config, i18n, image/video storage
database/         SQL migrations and seeds
web/              Next.js app, docs site, OpenAPI generator
tools/videoforge  Python video pipeline (transcribe, cut, caption, render)
```

## Documentation

- [`API.md`](API.md) — every REST endpoint
- [`ENDPOINTS.md`](ENDPOINTS.md) — every Telegram command, button and wizard step
- [`TIKTOK_CONNECTION.md`](TIKTOK_CONNECTION.md) · [`INSTAGRAM_CONNECTION.md`](INSTAGRAM_CONNECTION.md) — platform setup
- [`ROADMAP.md`](ROADMAP.md) — what comes next
- Live docs: <https://autosmm.app/docs>

## Contributing

Bug reports, platform adapters and translations are the most useful contributions.
Start with [CONTRIBUTING.md](CONTRIBUTING.md). `make test` must stay green — it runs
the Go suites plus the Python video tests.

If this saves you time, a ⭐ helps other people find it. That is genuinely how a
project like this gets discovered.

## License

[AGPL-3.0](LICENSE). Use it, self-host it, modify it. If you run a modified version as
a network service, publish your changes.