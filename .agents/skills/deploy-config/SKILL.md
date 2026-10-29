---
name: deploy-config
description: "Add or change runtime configuration and the GitHub Actions/VPS deployment: internal/infrastructure/config, .env.example, .github/workflows/deploy.yml, systemd units and environment-scoped secrets/vars. Use when introducing an env var or secret, changing production/development deploys, fixing CI build-web env (NEXT_PUBLIC_* is inlined at build time), or updating the bot/webapi/web services."
---

# Configuration & deployment

Two Go services (`cmd/bot`, `cmd/webapi`) and a prebuilt Next.js standalone server run on a VPS
under systemd, deployed by `.github/workflows/deploy.yml` on pushes to `main` (production) and
`dev` (development).

## Decision: build-time or runtime?

| Consumer | Where the value must be set |
| - | - |
| Go (`cmd/bot`, `cmd/webapi`) | runtime `Environment=` in the systemd unit |
| `NEXT_PUBLIC_*` in the browser bundle | **`build-web` job env at build time** — inlined by Next, invisible to runtime env |
| Next server-only code (`process.env.*` outside `NEXT_PUBLIC_`) | runtime `Environment=` on `smm-web-*` |

Setting a `NEXT_PUBLIC_*` only on the server does nothing; setting a Go variable only in CI does
nothing.

## Checklist

- [ ] 1. `config.go` field + `Load()`
- [ ] 2. `.env.example` (and local `.env`, which is gitignored)
- [ ] 3. GitHub Environment secret/variable (production **and** development)
- [ ] 4. `deploy.yml` (`build-web` env and/or systemd `Environment=`)
- [ ] 5. Docs
- [ ] 6. Validation

## 1. Config

In `internal/infrastructure/config/config.go`:

```go
type Config struct {
    // SupportEmail is shown in the web UI footer.
    SupportEmail string
}
// …
SupportEmail: getenv("SUPPORT_EMAIL", ""),
```

`getenv` treats an empty value as unset and returns the fallback. Group the field next to related
settings and document non-obvious defaults in a comment.

## 2. `.env.example`

Add the key with a safe placeholder and a short comment. Update the local `.env` too — it is
gitignored and must never be committed.

## 3. GitHub Environments

`build-web` and `deploy` select `environment: production` on `main` and `development` on `dev`.
Create the secret/variable in **both** environments (Settings → Environments). Reference it as:

```yaml
env:
  SUPPORT_EMAIL: ${{ secrets.SUPPORT_EMAIL || vars.SUPPORT_EMAIL }}
```

## 4. Workflow

- Build-time values → the `build-web` job `env:` (alongside `NEXT_PUBLIC_API_BASE_URL` and
  `NEXT_PUBLIC_GA_MEASUREMENT_ID`). That job runs `npm ci` + `npm run build` before packaging
  `.next/standalone`.
- Runtime Go values → the `deploy` job's systemd
  `Environment="SUPPORT_EMAIL=$SUPPORT_EMAIL"` lines for `smm-bot-<ref>`, `smm-webapi-<ref>`
  and/or `smm-web-<ref>`.
- Standalone packaging copies `public/.` into `.next/standalone/public/`; copying the directory
  itself nests it as `public/public` and 404s every static asset.

## 5. Docs

Update `README.md` (feature/env list), `.env.example`, and `web/README.md` for frontend-only
variables. If the change affects an API contract, also follow `api-endpoint`.

## 6. Validate

```bash
go build ./...
cd web && npm run build && cd ..
git status --short     # no .env, no build artifacts
```

Then re-read the rendered `deploy.yml` diff: every `${{ … }}` must resolve to an existing
secret/variable in both environments.

## Never commit

- `.env` / `.env.local` (gitignored)
- `bot`, `webapi`, `web-build.tar.gz`, `.next/`, `node_modules/`
