# Connecting a TikTok account

The bot connects TikTok through **TikTok Login Kit (OAuth 2.0)**. The user never types IDs or tokens: in Telegram, **client → 🔗 Connect TikTok** sends an *Authorize with TikTok* button. After the account owner approves, TikTok redirects to the backend callback, which stores the account's **`open_id`** (TikTok's unique per-app ID for the user — not the @username), the access token (24 h) and refresh token (~365 days). Access tokens are refreshed automatically before publishing, and the Telegram chat is notified when the connection succeeds or fails.

The same flow is available in the **web UI**: header **Edit client → Connect TikTok** calls
`POST /api/v1/clients/{id}/tiktok/authorize` and redirects to TikTok. The signed `state` carries a `web`
source, so after the callback saves the `open_id` and tokens it redirects back to
`{WEB_UI_BASE_URL}/?tiktok=connected|failed&client_id={id}` (set `WEB_UI_BASE_URL` on `cmd/webapi`), where
the UI refreshes the client's `tiktok_connected` status and token expiries.

Your **client key** and **client secret** are app credentials used only by the backend.

## Backend setup (implemented)

1. In [developers.tiktok.com](https://developers.tiktok.com) → your app, add **Login Kit** and **Content Posting API** (enable scopes `user.info.basic`, `video.publish`).
2. Register a **Redirect URI** that points to `cmd/webapi`'s callback, e.g. `https://api.example.com/oauth/tiktok/callback` (must be public HTTPS and match exactly).
3. Set in `.env` (both `cmd/bot` and `cmd/webapi` read these):
   ```
   TIKTOK_CLIENT_KEY=...
   TIKTOK_CLIENT_SECRET=...
   TIKTOK_REDIRECT_URI=https://api.example.com/oauth/tiktok/callback
   TIKTOK_STATE_SECRET=...   # optional, defaults to JWT_SECRET
   ```
   `cmd/webapi` must be running and reachable at that URL, and should have `TELEGRAM_BOT_TOKEN` set so it can message the user.
4. Apply the migration: `make migration-up` (adds `tiktok_refresh_token` and `tiktok_refresh_token_expires_at` to `clients`).
5. While the app is **unaudited**, add each TikTok account as a *target user* (Sandbox) in the developer portal, and note posts are forced private (`SELF_ONLY`). The Meta/TikTok contact details shown in the bot come from `CONTACT_EMAIL` / `CONTACT_TELEGRAM`.
6. If any of the three `TIKTOK_*` settings is missing, the bot falls back to the manual flow below (with an explanatory message).

How it works in code: `internal/adapters/tiktokoauth` (signed, 30-minute `state` binding client + chat; code exchange; refresh), wired in `cmd/webapi/main.go` (`GET /oauth/tiktok/callback`) and `cmd/bot/main.go`; `internal/adapters/publisher/tiktok.go` refreshes tokens before posting.

## Remaining (not code)

- [ ] **Domain/URL verification**: publishing uses `PULL_FROM_URL`, so verify the domain/URL prefix of your media host (S3/CDN) in the TikTok portal → Content Posting API → URL properties.
- [ ] **App audit**: submit for TikTok audit; until then posts are private only. After approval, consider making the privacy level configurable (`/post/publish/creator_info/query/`).
- [x] Telegram notice when a refresh token itself expires (~365 days): `tiktokoauth.ExpiryNotifier` (runs in `cmd/bot`, every 6 h) warns 7 days ahead and once more when expired; users just tap Connect TikTok again. Needs migration `000027`.
- Expiry is visible in the bot's client profile and in the web API (`tiktok_token_expires_at`, `tiktok_refresh_token_expires_at` on `/api/v1/clients`).
- TikTok audit URLs: Terms of Service `https://<web-ui-host>/terms`, Privacy Policy `https://<web-ui-host>/privacy` (public pages in `web/`).

## Manual flow (fallback / debugging)

1. In [developers.tiktok.com](https://developers.tiktok.com) → your app → add the **Login Kit** and **Content Posting API** products, and enable the `user.info.basic` and `video.publish` scopes. Add a **Redirect URI** (any HTTPS URL you control, e.g. a page that just shows the `code` query param).
2. While the app is unaudited, add the client's TikTok account under **Sandbox → Target Users** (or the app's test users). Unaudited apps can only post with `privacy_level=SELF_ONLY` (private) – which is what the adapter currently sends.
3. Open the authorization URL in a browser logged in as the TikTok account:
   ```
   https://www.tiktok.com/v2/auth/authorize/?client_key=CLIENT_KEY&scope=user.info.basic,video.publish&response_type=code&redirect_uri=REDIRECT_URI&state=anything
   ```
4. Approve. TikTok redirects to `REDIRECT_URI?code=...`. Copy the `code` (URL-decode it).
5. Exchange it for tokens:
   ```
   curl -X POST https://open.tiktokapis.com/v2/oauth/token/ \
     -H 'Content-Type: application/x-www-form-urlencoded' \
     -d 'client_key=CLIENT_KEY&client_secret=CLIENT_SECRET&code=CODE&grant_type=authorization_code&redirect_uri=REDIRECT_URI'
   ```
   The response contains `open_id`, `access_token`, `refresh_token`, `expires_in`.
6. In the bot: client → connect TikTok → send `open_id`, then `access_token`.

Manually entered tokens expire after 24 h and are not refreshed, so use this only for testing.

