# Contributing

Thanks for looking. This is a small, single-maintainer project, so the fastest way to
get a change merged is to keep it focused and make it easy to verify.

## The three most useful contributions

1. **Platform adapters.** Every network is a `ports.SocialPublisher` implementation in
   `internal/adapters/publisher/`. Pinterest, Threads, Bluesky, Mastodon and Reddit are
   all welcome.
2. **Translations.** Four languages today (English, Spanish, Russian, German) in
   `internal/infrastructure/i18n/translations.go` for the bot and
   `web/src/lib/i18n/*.ts` for the web app.
3. **Bug reports with a reproduction.** The Telegram conversation is the product, so a
   report that lists the exact messages sent is worth more than a description.

## Before you open a PR

```bash
go build ./...
go vet ./...
make test              # Go suites plus tools/videoforge (Python)
gofmt -l internal database
```

For anything under `web/`:

```bash
cd web
npx tsc --noEmit
npm run lint
npm run openapi        # if you added or changed a REST route
```

`make test` is the same target CI runs before deploying, so a red local run is a
blocked release — not a warning.

## Rules of the codebase

- **Hexagonal boundaries are load-bearing.** `internal/application` must not import
  `internal/adapters/*`. If you need something from the outside world, add a port in
  `internal/ports` and implement it in an adapter. Test fakes live next to the tests
  that use them.
- **New user-visible strings go in four languages at once.** A key present in English
  only shows the raw identifier to Spanish, Russian and German users.
- **Anything a user reads must be true.** In particular, never tell a user to configure
  something on a platform's developer portal: that is the operator's job, not theirs.
- **Keep the docs in sync in the same commit.** `ENDPOINTS.md` for bot commands and
  callbacks, `API.md` plus `web/public/openapi.json` for REST routes, `ROADMAP.md` for
  completed items.
- **Migrations are additive.** `ADD COLUMN ... DEFAULT` is fine; dropping or rewriting
  needs a discussion first.

## Commit messages

Explain *why*, in the imperative, and say what you verified. A subject under 72
characters and a body that describes the failure mode being fixed is ideal. If the
change alters user-visible behaviour, say so explicitly.

## Reporting security issues

Do not open a public issue. See [SECURITY.md](SECURITY.md).

## License

By contributing you agree that your contribution is licensed under AGPL-3.0.