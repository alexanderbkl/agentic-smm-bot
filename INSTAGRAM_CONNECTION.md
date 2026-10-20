# Connecting an Instagram account

Instagram publishing uses Meta's Graph API. The bot asks for two values per client
(**🔗 Connect Instagram**):

1. **Instagram account ID** – the numeric Instagram Business/Creator account ID (not the @username).
2. **Long-lived access token** – a Meta Graph API token for that account.

## Prerequisites

- The Instagram account must be a **Business or Creator** account, linked to a Facebook Page.
- You need a Meta app (developers.facebook.com) with the *Instagram Graph API* / Facebook Login product.
- The account owner must be a role-holder (admin/developer/tester) of the app while it is in Development mode, or the app must be live with `instagram_basic`, `instagram_content_publish` and `pages_show_list` approved.
- Publishing needs a publicly reachable HTTPS image URL, so `S3_BUCKET` (see `.env.example`) must be configured.

## Steps

1. In [Graph API Explorer](https://developers.facebook.com/tools/explorer/) select your app and generate a user token with `instagram_basic`, `instagram_content_publish`, `pages_show_list`, `pages_read_engagement`.
2. Get the account ID: `GET /me/accounts` → pick the Page ID → `GET /{page-id}?fields=instagram_business_account`. The `instagram_business_account.id` is the value the bot asks for.
3. Exchange for a long-lived token (~60 days):
   `GET /oauth/access_token?grant_type=fb_exchange_token&client_id={app-id}&client_secret={app-secret}&fb_exchange_token={short-lived-token}`
4. In the bot: open the client → **🔗 Connect Instagram** → send the account ID, then the token.

## Notes

- When the token expires the bot says "Instagram access token is invalid or has expired"; repeat step 3–4.
- `INSTAGRAM_API_VERSION` in `.env` selects the Graph API version.
