# agentic-smm-bot

Golang boilerplate for a Telegram SMM bot built with hexagonal architecture.

## Includes

- Telegram bot entrypoint (`cmd/bot`)
- PostgreSQL connection boilerplate with GORM (`internal/adapters/postgres`)
- Database-first GORM Gen generator (`make gen` via `gorm.io/gen/tools/gentool`)
- SQL migration boilerplate (`database/migrations`)
- SQL seed boilerplate (`database/seeds`)
- Environment config with `.env` and `.env.example`

## Make targets

- `make deps` - install/update Go module dependencies
- `make gen` - run GORM Gen with database-first introspection
- `make run` - run Telegram bot
- `make test` - run tests
- `make migration-up` - apply migrations (`DATABASE_URL` required)
- `make migration-down` - rollback one migration (`DATABASE_URL` required)
- `make seed` - run SQL seed file (`DATABASE_URL` required)
