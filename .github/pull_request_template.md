## What this changes

<!-- One paragraph. What was broken or missing, and why this shape. -->

## Verified with

- [ ] `go build ./... && go vet ./...`
- [ ] `make test`
- [ ] `cd web && npx tsc --noEmit && npm run lint` (if `web/` changed)
- [ ] `npm run openapi` (if a REST route changed)

## Checklist

- [ ] New user-visible strings exist in all four languages (en, es, ru, de)
- [ ] `ENDPOINTS.md` / `API.md` / `ROADMAP.md` updated in this same commit
- [ ] No new import from `internal/application` into `internal/adapters`
- [ ] Nothing tells the user to configure a platform's developer portal
- [ ] No secrets, tokens or real chat IDs in the diff or the tests
