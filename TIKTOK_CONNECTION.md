# Connecting a TikTok account

The bot's **Connect TikTok** wizard asks for two values per client:

1. **`open_id`** – TikTok's unique, per-app identifier for a TikTok user. It is *not* the @username. You get it when the user authorizes **your app** via OAuth (it is returned together with the access token).
2. **Access token** – an OAuth `user access token` with the `video.publish` (and/or `video.upload`) scope. It is valid for 24 hours and can be refreshed with a refresh token (valid ~365 days).

Your **client key** and **client secret** (TikTok developer portal → your app) are *app* credentials. They are used to obtain the two values above; they are never typed into the bot.

## Manual flow (works today, no backend changes)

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

The access token lasts only 24 h, so manual use is for testing. For real use, implement the backend work below.

## What is left to configure on the backend (to delegate to a coding agent)

Current state: `internal/adapters/publisher/tiktok.go` publishes videos (PULL_FROM_URL) using the stored `tiktok_open_id` / `tiktok_access_token`. Nothing else exists: no OAuth, no callback, no refresh, and the client key/secret are not read anywhere.

TODO:

- [ ] **Config**: add `TIKTOK_CLIENT_KEY`, `TIKTOK_CLIENT_SECRET`, `TIKTOK_REDIRECT_URI` to `internal/infrastructure` config and `.env.example`.
- [ ] **OAuth callback endpoint** in `cmd/webapi` (e.g. `GET /oauth/tiktok/callback`, public HTTPS, must exactly match the Redirect URI registered in TikTok): validate a signed/random `state` that maps to the client ID, exchange `code` at `https://open.tiktokapis.com/v2/oauth/token/`, then store `open_id`, access token, expiry via `ClientRepository.UpdateTikTokCredentials`.
- [ ] **Bot flow**: make **Connect TikTok** send the user an authorization link (with `state`) instead of asking for `open_id`/token by hand; notify the chat on success.
- [ ] **Refresh tokens**: add a `tiktok_refresh_token` column (migration + `make gen`), and refresh the access token (`grant_type=refresh_token`) when expired or on an auth error before publishing.
- [ ] **Domain verification / URL ownership**: because publishing uses PULL_FROM_URL, verify the domain/URL prefix of the media host (S3/CDN) in TikTok developer portal → Content Posting API → URL properties.
- [ ] **App audit**: submit the app for TikTok audit; until then posts are forced private (`SELF_ONLY`). After approval, let the privacy level be configurable (query `/post/publish/creator_info/query/` for allowed options).
- [ ] Update `ENDPOINTS.md`, `API.md`, and tests accordingly.
