---
name: db-migration
description: "Create and apply PostgreSQL migrations and seeds with make migration-new/up/down, then regenerate database-first GORM Gen code with make gen and wire the change through domain, ports and postgres repositories. Use when adding or altering tables, columns, indexes or constraints, when a nullable column needs a pointer override in tools/gen/main.go, or when adding a repository method."
---

# Database migration + GORM Gen

The schema is owned by SQL migrations; Go query code is **generated** from the live database.
Never hand-edit `internal/infrastructure/db/query` or its `model` package.

## Checklist

- [ ] 1. Scaffold with `make migration-new`
- [ ] 2. Write up, down and seed
- [ ] 3. Apply and roll back locally
- [ ] 4. Nullable columns → pointer overrides in `tools/gen/main.go`
- [ ] 5. `make gen`
- [ ] 6. Domain / ports / postgres repository
- [ ] 7. Validation green

## 1. Scaffold

```bash
make migration-new NAME=add_user_last_login
```

Creates three files with the next shared six-digit id (shared across `database/migrations` and
`database/seeds`):

```
database/migrations/00000N_add_user_last_login.up.sql
database/migrations/00000N_add_user_last_login.down.sql
database/seeds/00000N_seed_add_user_last_login.sql
```

`NAME` is normalized to lowercase snake_case. Never renumber or reuse an id.

## 2. SQL

- Up: `ALTER TABLE … ADD COLUMN IF NOT EXISTS …`, `CREATE TABLE IF NOT EXISTS …`, and
  `CREATE INDEX IF NOT EXISTS`.
- Down: actually reverse the up (`DROP COLUMN`, `DROP TABLE`, `DROP INDEX`), in reverse order for
  multi-statement migrations.
- Seed: safe to re-run (`INSERT … ON CONFLICT DO NOTHING`). Leave a comment when no seed is needed.

## 3. Apply

```bash
set -a && source .env && set +a
make migration-up
make migration-down     # verify the rollback
make migration-up       # and that it re-applies
```

## 4. Nullable columns (the usual trap)

GORM Gen renders nullable columns as plain scalars, so `Create` inserts `0`/`""`, which can violate
a foreign key or lose the difference between "not set" and a real zero value. Add an override in
`tools/gen/main.go`:

- Find the table's branch in `main` (`g.GenerateModel(tableName, gen.FieldModify(...))`) or add one.
- Add or extend a `nullableXFields(f gen.Field) gen.Field` helper:

```go
func nullableUserFields(f gen.Field) gen.Field {
    if f.ColumnName == "last_login_at" {
        f.Type = "*time.Time"
    }
    return f
}
```

Mapping: nullable FK/id → `*int64`, money → `*float64`, timestamp → `*time.Time`, optional
text → `*string`. Existing helpers live at the bottom of the file (`nullableAPITokenFields`,
`nullablePostDraftSchedulingFields`, `nullableGeneratedVideoFields`, …).

## 5. Regenerate

```bash
set -a && source .env && set +a
make gen        # or GEN_DATABASE_URL=... make gen
```

`tools/gen` introspects `GEN_DATABASE_URL ?? DATABASE_URL` and skips `river_*` tables on purpose.
Review the generated diff; if it is empty, the migration was probably not applied to the database
being introspected.

## 6. Wire it through

- `internal/domain/<entity>.go` — field plus any invariant helpers.
- `internal/ports/<entity>_repository.go` — interface method (consumer-side interface).
- `internal/adapters/postgres/<entity>_repository.go` — GORM implementation using the generated
  query package; translate `gorm.ErrRecordNotFound` into the domain error.
- Wire the repository in both `cmd/bot/main.go` and `cmd/webapi/main.go`.

## 7. Validate

```bash
gofmt -l . && go vet ./...
go test ./...
go build ./cmd/bot ./cmd/webapi
```

If an API payload changed, continue with `api-endpoint`.
