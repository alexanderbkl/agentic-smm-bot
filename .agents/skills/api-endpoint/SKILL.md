---
name: api-endpoint
description: "Add, change or remove a REST endpoint in the Go web API and keep every contract in sync. Covers internal/adapters/httpapi routing/handlers/DTOs, application.WebUseCase, error-to-status mapping, web/scripts/generate-openapi.mjs → npm run openapi, TestOpenAPISpecMatchesRoutes, API.md and web/content/docs. Use when adding a /api/v1 route or changing a request/response shape or status code."
---

# Add or change a REST endpoint

The API lives in `internal/adapters/httpapi` (transport) and `internal/application` (business
rules). `cmd/webapi` serves it; the Next.js app in `web/` consumes it through its `/api/v1` rewrite.

## Checklist

- [ ] 1. Route registered
- [ ] 2. Handler + DTO
- [ ] 3. Use case method
- [ ] 4. Status/error mapping
- [ ] 5. OpenAPI regenerated
- [ ] 6. `API.md` + Fumadocs updated
- [ ] 7. Frontend types/caller updated
- [ ] 8. Validation green

## 1. Route

In `internal/adapters/httpapi/httpapi.go`:

```go
mux.Handle("POST /api/v1/things", s.auth(s.handleCreateThing))
mux.Handle("GET /api/v1/things/{id}", s.auth(s.handleGetThing))
```

- `s.auth(...)` accepts a session JWT **or** a personal `smm_live_…` API token.
- `s.sessionOnly(...)` is only for routes that manage API tokens themselves.
- Unauthenticated routes (no `s.auth`) are limited to `/auth/exchange` and `/healthz`.
- Media routes may also authenticate with `?access_token=` because `<img>`/`<video>` cannot send
  headers.

## 2. Handler + DTO

- Handler goes in the matching `*_handlers.go`; use `decodeJSON`, `writeJSON` and `writeError`.
- Request/response structs go in `dto.go`: unexported (`createThingRequest`), snake_case JSON
  tags, plus a `toThingDTO(domain.Thing)` mapper. Never expose `domain` structs directly.
- Handlers stay thin: decode → call the use case → map the error → write JSON.

## 3. Use case

Add the method to `internal/application/web_usecase.go` or a `web_*.go` file next to the related
feature. Keep HTTP out of it: take plain values, return domain values/errors. Verify ownership and
return `application.ErrForbidden` for another user's resource.

## 4. Status codes

| Condition | Status |
| - | - |
| Missing or invalid input | `400` |
| Missing or invalid credential | `401` |
| Insufficient credits | `402` |
| Not owned (`application.ErrForbidden`) | `403` |
| Missing / not found | `404` |
| Unexpected error | `500` (log the cause, return a generic message) |

## 5. OpenAPI (required)

1. Add the path and schemas to `web/scripts/generate-openapi.mjs`. Helpers: `obj`, `str`, `int`,
   `num`, `bool`, `time`, `arr`, `ref`, `res`, `op`; response sets `COMMON`, `OWNED`,
   `GENERATION`; auth `SESSION_ONLY`.
2. Regenerate and check the drift test:

```bash
cd web && npm run openapi && cd ..
go test ./internal/adapters/httpapi -run TestOpenAPISpecMatchesRoutes
```

The test fails when a registered route is missing from the spec **or** from the generator script.

## 6. Docs (same change)

- `API.md` — request/response example and status codes.
- `web/content/docs/endpoints/<group>.mdx` — public docs (add the page to `meta.json` for a new
  group).

## 7. Frontend

- Add the type to `web/src/types/api.ts`.
- Call it from `web/src/lib/api.ts` or the component with `apiFetch<T>`; follow the `frontend`
  skill.

## 8. Validate

```bash
gofmt -l . && go vet ./...
go test ./...
cd web && npm run lint && npm run build
git status --short     # openapi.json must be part of the change
```

If the schema changed, create the migration with the `db-migration` skill first.
