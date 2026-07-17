# agentic-smm-bot

Golang boilerplate for a Telegram SMM bot built with hexagonal architecture.

## Includes

- Telegram bot entrypoint (`cmd/bot`)
- PostgreSQL connection boilerplate with GORM (`internal/adapters/postgres`)
- Database-first GORM Gen generator (`make gen` via isolated `tools/gen` module)
- SQL migration boilerplate (`database/migrations`)
- SQL seed boilerplate (`database/seeds`)
- Environment config with `.env` and `.env.example`

## Make targets

- `make deps` - install/update Go module dependencies
- `make gen` - run GORM Gen with database-first introspection
- `GEN_DATABASE_URL=... make gen` - optionally use a generation-specific database URL instead of `DATABASE_URL`
- `make run` - run Telegram bot
- `make test` - run tests
- `make migration-up` - apply migrations (`DATABASE_URL` required)
- `make migration-down` - rollback one migration (`DATABASE_URL` required)
- `make seed` - run SQL seed file (`DATABASE_URL` required)
