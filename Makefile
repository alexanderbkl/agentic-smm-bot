APP_NAME=agentic-smm-bot
MIGRATIONS_DIR=database/migrations
SEEDS_DIR=database/seeds

.PHONY: deps gen run test migration-up migration-down seed

deps:
	go mod tidy

gen:
	@test -n "$$DATABASE_URL" || (echo "DATABASE_URL is required for database-first gorm gen"; exit 1)
	go run gorm.io/gen/tools/gentool -dsn "$$DATABASE_URL" -outPath internal/infrastructure/db/query -modelPkgName model

run:
	go run ./cmd/bot

test:
	go test ./...

migration-up:
	migrate -path $(MIGRATIONS_DIR) -database "$$DATABASE_URL" up

migration-down:
	migrate -path $(MIGRATIONS_DIR) -database "$$DATABASE_URL" down 1

seed:
	psql "$$DATABASE_URL" -f $(SEEDS_DIR)/000001_seed_campaigns.sql
