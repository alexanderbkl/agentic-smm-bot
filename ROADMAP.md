### Telegram Bot Architecture & Command Roadmap

Here is the structured command map and routing architecture for your backend. Commands are designed as clean entry points, while `/callback_queries` manage the multi-step interactive flows.

* **`/start`** $\rightarrow$ `Auth & Onboarding Handler` — **[x] Implemented**
* Checks if the user exists in the database (`users` table, keyed by `telegram_id`).
* Returns a persistent reply keyboard with main actions: **[New Client]**, **[My Clients]**, **[Support]**.


* **`/new_client`** $\rightarrow$ `Client Onboarding Controller` — **[x] Implemented**
* Triggers a stateful wizard (Finite State Machine) to collect questionnaire data.
* `POST /api/v1/clients` $\rightarrow$ Stores base data: *Name, Material, Goals, Platform, Language*.
* $\rightarrow$ Triggers `Niche Analysis Worker` (Asynchronous LLM job to build the Target Persona/System Prompt).


* **`/clients`** $\rightarrow$ `Client Management View` — **[x] Implemented**
* `GET /api/v1/clients` $\rightarrow$ Returns an inline keyboard list of active clients.
* Selecting a client routes to: `Client Dynamic Context Switcher` (Locks the active client ID to the user's current session cache).
* Presents client-specific sub-menus via callback buttons:
* `cb_client_profile` $\rightarrow$ View/Edit settings.
* `cb_client_generate` $\rightarrow$ Direct jump to content creation.




* **`/create_post`** $\rightarrow$ `Content Engine Router`
* Validates if a client session is locked; if not, redirects to `/clients`.
* `GET /api/v1/llm/post-ideas` $\rightarrow$ Injects client system prompt + current input. Returns 3 variations + tags.
* `GET /api/v1/llm/image-prompt` $\rightarrow$ Generates standard prompt strings optimized for Midjourney/DALL-E.


* **`/reels`** $\rightarrow$ `Short Form Video Planner`
* `GET /api/v1/llm/reels-ideas` $\rightarrow$ Pulls target audience pain points from the DB. Generates 3 hooks, audio concepts, and visual pacing descriptions.


* **`/stories`** $\rightarrow$ `Daily Engagement Engine`
* `GET /api/v1/llm/stories-sequence` $\rightarrow$ Generates a 3-to-5 frame narrative arc (e.g., Question sticker idea $\rightarrow$ Agitation $\rightarrow$ Solution/Offer).


* **`/schedule`** $\rightarrow$ `Publishing Queue Manager`
* Asks user to select a pending post draft from the cache.
* Prompts for a date/time string (parsed via natural language parser like `chrono-node`).
* `POST /api/v1/scheduler/enqueue` $\rightarrow$ Registers a payload in Redis/Celery or BullMQ.
* *Webhook Trigger* $\rightarrow$ Executes the platform API push and sends a notification message back to the Telegram chat. *****


* **`/competitors`** $\rightarrow$ `Market Intelligence Suite`
* Prompts the user to type in competitor handles or copy-paste text blocks.
* `POST /api/v1/analysis/competitors` $\rightarrow$ Summarizes strategy, gaps, and offers actionable growth checklists. *****


* **`/analytics`** $\rightarrow$ `Performance Dashboard`
* Prompts the user for a time frame or file upload.
* `GET /api/v1/analytics/weekly` $\rightarrow$ Reads direct API insights metrics OR parses user-uploaded CSV exports into an LLM-summarized report card. *****


* **`/auto_reply`** $\rightarrow$ `Conversational Webhook Config`
* Provides a toggle switch to activate or deactivate automated comment/DM responses.
* `PATCH /api/v1/webhooks/toggle` $\rightarrow$ Updates live event listener flags. *****



---

### ⚠️ Technical Risk Matrix

***** `/schedule` (Post Automation)

> **Warning:** Direct publishing via native APIs requires official Developer App verification from Meta and TikTok. If you use headless browser automation (like Puppeteer) to circumvent official API tokens, the client accounts will face immediate shadowbans or permanent suspension.

***** `/competitors` (Live Data Obstruction)

> **Warning:** You cannot scrape Instagram, TikTok, or LinkedIn directly from the backend without your server IPs getting instantly rate-limited or blocked by Cloudflare/Akamai defenses. This module must rely heavily on the user manually copy-pasting text or utilizing expensive third-party proxy scrapers (like Apify).

***** `/analytics` & `/auto_reply` (Walled Garden Constraints)

> **Warning:** True automated messaging and live metrics tracking require long-lived user access tokens (OAuth 2.0). Meta enforces a strict 60-day token expiration policy. Your system must implement robust token-refresh mechanics and a clean UI state for when clients inevitably disconnect, otherwise webhooks will silently fail.

---

Whenever you are ready, let me know, and we can map out the precise Mermaid sequence or state diagram for this architecture!