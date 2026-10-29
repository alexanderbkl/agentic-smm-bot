---
name: frontend
description: "Implement and modify the Next.js 16 App Router frontend in web/ — pages, client components, contexts, hooks, Tailwind v4 styling, API calls, auth guard and i18n. Use when adding or changing a page, component, form, modal or client-side data fetch under web/src, when wiring a new /api/v1 response into the UI, or when adding a translation key to web/src/lib/i18n."
---

# Frontend (Next.js web app)

Work in `web/`. This is **Next.js 16.3.4** (App Router, React 19, Tailwind v4, webpack), not the
Next.js in your training data.

## Read first

1. `web/AGENTS.md` — warns that this Next.js version has breaking changes; consult
   `web/node_modules/next/dist/docs/` before writing code. `next dev` regenerates this file:
   never "fix" its diff, and keep it if it shows up in `git status`.
2. `web/next.config.ts` — `output: "standalone"` and the `/api/v1/:path*` rewrite
   (`API_PROXY_TARGET` → `NEXT_PUBLIC_API_BASE_URL` → `http://localhost:8080`).
3. `web/package.json` — scripts run with `--webpack`; `build:offline` mocks Google Fonts.
4. The route/component you are changing, plus one sibling that already works.

## Layout

| Path | Purpose |
| - | - |
| `web/src/app/<route>/page.tsx` | App Router pages (mostly server components) |
| `web/src/components/` | client components (`app-shell`, `sidebar`, modals, cards) |
| `web/src/contexts/` | `auth`, `client`, `i18n`, `theme`, `toast` providers |
| `web/src/hooks/` | `use-me`, `use-media-query`, … |
| `web/src/lib/` | `api.ts`, `auth.ts`, `theme.ts`, `i18n/`, `utils.ts` |
| `web/src/types/api.ts` | TypeScript mirrors of the Go DTOs |

Provider nesting is fixed in `web/src/app/providers.tsx`:
Theme → Auth → I18n → Toast → Client → AuthGuard → AppShell. Add a new provider inside the layer
that matches its dependencies.

## Data fetching

- Use `apiFetch<T>(path, init)` or `publicApiFetch<T>` from `@/lib/api`; never call `fetch` on the
  backend origin directly (the rewrite keeps the browser same-origin and avoids mixed content).
- `ApiError` carries `status` and the parsed body; a 401 clears the session and redirects to
  `/login`.
- Keep request/response types in `web/src/types/api.ts` aligned with
  `internal/adapters/httpapi/dto.go` (see the `api-endpoint` skill).

## UI conventions

- `"use client"` only when hooks, state, effects or browser APIs are needed; keep pages server-side.
- Reuse `ConfirmModal`, `EmptyState`, `MediaModal`, `useToast().notify`, `cn()` from
  `@/lib/utils`, and `lucide-react` icons instead of adding new primitives or emoji.
- User-facing strings never live in JSX: `const t = useT()` from `@/contexts/i18n-context`, then
  `t("section.key", { name })`.

## Adding a translation key

Add the key to **all four** dictionaries or `npm run build` fails:

- `web/src/lib/i18n/en.ts` (source of truth — `Dict` is derived from it)
- `web/src/lib/i18n/es.ts`, `ru.ts`, `de.ts`

Use `{name}` placeholders (the web interpolator), not Go's `%s`. Keep keys dotted and
feature-prefixed (`history.`, `sidebar.`, `settings.`). The Go bot has a separate table in
`internal/infrastructure/i18n/translations.go` — see the `telegram-command` skill.

## Validate

```bash
cd web
npm run lint
npm run build          # npm run build:offline if Google Fonts is unreachable
```

Never commit `.next/` output or `node_modules/`. If you changed an API contract, also run the
checks in the `api-endpoint` skill.
