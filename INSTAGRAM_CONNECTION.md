# Connecting an Instagram account

Instagram publishing uses Meta's Graph API. The bot asks for two values per client
(**🔗 Connect Instagram**):

1. **Instagram account ID** – the numeric Instagram Business/Creator account ID (not the @username).
2. **Long-lived access token** – a Meta Graph API token for that account.

## Don't want to do this yourself?

Instagram access is granted through the developer's Meta app. While that app is in Development mode, your account must be added to its authorized accounts (testers/roles). Contact the developer and he'll add it and help with the token:

- 📧 asederado@gmail.com
- 💬 Telegram: [@codingtheworldonelineatatime](https://t.me/codingtheworldonelineatatime)

The bot shows this same guide (with a contact button) when you tap **🔗 Connect Instagram**, and so does the web UI (**Edit client → Connect Instagram**), which reads the contacts from `GET /api/v1/integrations`. The contact details are configurable via `CONTACT_EMAIL` / `CONTACT_TELEGRAM`.

## Prerequisites

- The Instagram account must be a **Business or Creator** account, linked to a Facebook Page.
- You need a Meta app (developers.facebook.com) with the *Instagram Graph API* / Facebook Login product.
- The account owner must be a role-holder (admin/developer/tester) of the app while it is in Development mode, or the app must be live with `instagram_basic`, `instagram_content_publish` and `pages_show_list` approved.
- Publishing needs a publicly reachable HTTPS image URL, so `S3_BUCKET` (see `.env.example`) must be configured.

## Creating the Meta app (bot owner, one-time)

1. [developers.facebook.com](https://developers.facebook.com/apps) → **Create App** → type *Business*.
2. Add **Facebook Login for Business** (or Facebook Login) and the **Instagram Graph API** product.
3. Request permissions: `instagram_basic`, `instagram_content_publish`, `pages_show_list`, `pages_read_engagement` (standard access works for accounts that hold a role in the app; Advanced Access requires App Review).
4. Add each client under **App roles → Roles** (or Instagram Testers) so their account is authorized while the app is in Development mode.

## Steps

1. In [Graph API Explorer](https://developers.facebook.com/tools/explorer/) select your app and generate a user token with `instagram_basic`, `instagram_content_publish`, `pages_show_list`, `pages_read_engagement`.
2. Get the account ID: `GET /me/accounts` → pick the Page ID → `GET /{page-id}?fields=instagram_business_account`. The `instagram_business_account.id` is the value the bot asks for.
3. Exchange for a long-lived token (~60 days):
   `GET /oauth/access_token?grant_type=fb_exchange_token&client_id={app-id}&client_secret={app-secret}&fb_exchange_token={short-lived-token}`
4. In the bot: open the client → **🔗 Connect Instagram** → send the account ID, then the token.
   Or in the web UI: **Edit client → Connect Instagram** → paste both values and save
   (`PUT /api/v1/clients/{id}/instagram` with `{ account_id, access_token }`).

## Notes

- When the token expires the bot says "Instagram access token is invalid or has expired"; repeat step 3–4.
- `INSTAGRAM_API_VERSION` in `.env` selects the Graph API version.
