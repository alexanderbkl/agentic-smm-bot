# Agentic SMM Bot Web UI

Next.js App Router frontend for the Telegram SMM bot.

## Run locally

```bash
npm install
npm run dev
```

## Required environment variable

Create a `.env.local` file (or copy `.env.example`) and set:

```bash
NEXT_PUBLIC_API_BASE_URL=http://localhost:8080
```

The browser calls same-origin `/api/v1/*`, which Next.js proxies (rewrites, resolved at build time) to `${NEXT_PUBLIC_API_BASE_URL}/api/v1` (or `API_PROXY_TARGET` if set). This avoids mixed-content errors when the site is HTTPS and the backend is HTTP.

## Notes

- Authentication uses one-time Telegram login tokens exchanged for JWTs.
- The default theme is dark, with a persisted dark/light toggle.
- Media URLs are authenticated by appending the JWT as an `access_token` query param for `<img>` and `<video>` rendering.
