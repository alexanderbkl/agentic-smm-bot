# Security

## Reporting a vulnerability

Please **do not** open a public issue. Use GitHub's private vulnerability reporting
on this repository (Security → Report a vulnerability), or message
[@alexanderbkl](https://t.me/alexanderbkl) on Telegram.

Include what you did, what happened, and what you expected. A proof of concept helps
enormously. You will get an answer within a few days.

## Scope

Anything that touches, on a deployment you do not own:

- another user's account, clients, posts, media or API tokens
- the Telegram bot's chat state or wizard state
- authentication: web login tokens, `smm_live_…` API tokens, JWT sessions
- credential handling for Instagram, TikTok and LinkedIn
- the upload paths (video upload, media generation)

## What the project already does

- API tokens are stored hashed, never in plaintext.
- Web login uses single-use, short-lived tokens minted by the bot.
- All client and draft lookups are scoped by owner, and a foreign ID is answered with
  the same error as a missing one.
- Secrets are read from the environment; nothing sensitive is committed.

## Out of scope

- Rate limits or cost exhaustion on your own API keys.
- Social platform approval decisions (Meta, TikTok, LinkedIn) — those are their calls.
- Vulnerabilities in a fork that has diverged from `main`.

## If you self-host

You are responsible for your own keys, database backups and network exposure. At
minimum: keep `JWT_SECRET` and platform secrets out of the repository, terminate TLS in
front of the web app, and do not expose PostgreSQL or the bot's internal ports.