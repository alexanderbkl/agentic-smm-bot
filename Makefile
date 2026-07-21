# to set env prefix from .env at makefile commands:
# set -a && source .env && set +a && ...

# detached run:
#mkdir -p logs run && bash -lc 'set -a; source .env; set +a; nohup make run > logs/logs.log 2>&1 & echo $! > run/bot.pid; echo "Started bot with PID $(cat run/bot.pid)"'
#tail -f logs/logs.log
#kill:
# Find candidate bot processes
#ps -eo pid,ppid,user,etime,args | grep -E '/root/.cache/go-build/.*/bot|go run ./cmd/bot|cmd/bot|agentic-smm-bot' | grep -v grep
# Kill all matches safely
#pkill -f '/root/.cache/go-build/.*/bot|go run ./cmd/bot|cmd/bot|agentic-smm-bot'
# Verify stopped
#pgrep -af '/root/.cache/go-build/.*/bot|go run ./cmd/bot|cmd/bot|agentic-smm-bot'

APP_NAME=agentic-smm-bot
MIGRATIONS_DIR=database/migrations
SEEDS_DIR=database/seeds
GEN_DATABASE_URL ?= $(DATABASE_URL)

.PHONY: deps gen run test migration-up migration-down migration-new seed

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

migration-new:
	@test -n "$(NAME)" || (echo "NAME is required, e.g. make migration-new NAME=create_users_table"; exit 1)
	@name=$$(printf '%s' "$(NAME)" | tr '[:upper:]' '[:lower:]' | sed -E 's/[^a-z0-9]+/_/g; s/^_+//; s/_+$$//; s/_+/_/g'); \
	if [ -z "$$name" ]; then \
		echo "NAME must contain at least one alphanumeric character"; \
		exit 1; \
	fi; \
	last_id=$$(printf '%s\n%s\n' \
		"$$(find "$(MIGRATIONS_DIR)" -maxdepth 1 -type f | sed -n 's#.*/\([0-9][0-9][0-9][0-9][0-9][0-9]\)_.*#\1#p')" \
		"$$(find "$(SEEDS_DIR)" -maxdepth 1 -type f | sed -n 's#.*/\([0-9][0-9][0-9][0-9][0-9][0-9]\)_.*#\1#p')" \
		| sed '/^$$/d' | sort | tail -n 1); \
	if [ -z "$$last_id" ]; then \
		last_id=000000; \
	fi; \
	next_id=$$(printf '%06d' "$$(expr "$$last_id" + 1)"); \
	up_file="$(MIGRATIONS_DIR)/$${next_id}_$${name}.up.sql"; \
	down_file="$(MIGRATIONS_DIR)/$${next_id}_$${name}.down.sql"; \
	seed_file="$(SEEDS_DIR)/$${next_id}_seed_$${name}.sql"; \
	for file in "$$up_file" "$$down_file" "$$seed_file"; do \
		if [ -e "$$file" ]; then \
			echo "Refusing to overwrite existing file: $$file"; \
			exit 1; \
		fi; \
	done; \
	printf '%s\n' '-- Write forward migration here.' > "$$up_file"; \
	printf '%s\n' '-- Write rollback migration here.' > "$$down_file"; \
	printf '%s\n' '-- Write seed statements here.' > "$$seed_file"; \
	echo "Created $$up_file"; \
	echo "Created $$down_file"; \
	echo "Created $$seed_file"

seed:
	@for f in $(SEEDS_DIR)/*.sql; do \
		echo "applying seed $$f"; \
		psql "${DATABASE_URL}" -f $$f || exit 1; \
	done
