# to set env prefix from .env at makefile commands:
# set -a && source .env && set +a && ...
APP_NAME=agentic-smm-bot
MIGRATIONS_DIR=database/migrations
SEEDS_DIR=database/seeds
GEN_DATABASE_URL ?= $(DATABASE_URL)

.PHONY: deps gen run test migration-up migration-down seed

deps:
	go mod tidy

gen:
	@test -n "$(GEN_DATABASE_URL)" || (echo "GEN_DATABASE_URL or DATABASE_URL is required for database-first gorm gen"; exit 1)
	cd tools/gen && GOWORK=off GEN_DATABASE_URL="$(GEN_DATABASE_URL)" go run .

run:
	go run ./cmd/bot

test:
	go test ./...

migration-up:
	migrate -path $(MIGRATIONS_DIR) -database ${DATABASE_URL} up

migration-down:
	migrate -path $(MIGRATIONS_DIR) -database ${DATABASE_URL} down 1

seed:
	@for f in $(SEEDS_DIR)/*.sql; do \
		echo "applying seed $$f"; \
		psql "${DATABASE_URL}" -f $$f || exit 1; \
	done
