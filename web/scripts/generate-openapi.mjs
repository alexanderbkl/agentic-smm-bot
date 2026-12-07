#!/usr/bin/env node
// Generates web/public/openapi.json (OpenAPI 3.1) for the REST API in
// internal/adapters/httpapi. Run with `npm run openapi` after changing a
// route, request/response shape or status code (see API.md). The Go test
// internal/adapters/httpapi/openapi_test.go fails if routes drift.
import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const ref = (name) => ({ $ref: `#/components/schemas/${name}` });
const res = (name) => ({ $ref: `#/components/responses/${name}` });
const json = (schema, extra = {}) => ({ content: { "application/json": { schema } }, ...extra });
const body = (schema, description) => ({ required: true, ...(description ? { description } : {}), ...json(schema) });
const ok = (description, schema) => (schema ? { description, ...json(schema) } : { description });
const obj = (properties, required = []) => ({ type: "object", properties, ...(required.length ? { required } : {}) });
const str = (description, extra = {}) => ({ type: "string", ...(description ? { description } : {}), ...extra });
const int = (description, extra = {}) => ({ type: "integer", format: "int64", ...(description ? { description } : {}), ...extra });
const num = (description, extra = {}) => ({ type: "number", ...(description ? { description } : {}), ...extra });
const bool = (description) => ({ type: "boolean", ...(description ? { description } : {}) });
const time = (description, nullable = false) => ({ type: nullable ? ["string", "null"] : "string", format: "date-time", ...(description ? { description } : {}) });
const arr = (items, description) => ({ type: "array", items, ...(description ? { description } : {}) });
const idParam = (description = "Resource ID") => ({ name: "id", in: "path", required: true, description, schema: { type: "integer", format: "int64" } });
const uploadIDParam = { name: "id", in: "path", required: true, description: "Upload ID", schema: { type: "string", pattern: "^[0-9a-f]{32}$" } };
const queryClientID = { name: "client_id", in: "query", required: true, description: "Client ID", schema: { type: "integer", format: "int64" } };

const COMMON = { 401: res("Unauthorized"), 500: res("InternalError") };
const OWNED = { ...COMMON, 400: res("BadRequest"), 403: res("Forbidden"), 404: res("NotFound") };
const GENERATION = { ...OWNED, 402: res("PaymentRequired") };
const SESSION_ONLY = [{ sessionJWT: [] }];

const op = (tag, operationId, summary, description, responses, extra = {}) => ({
  tags: [tag],
  operationId,
  summary,
  ...(description ? { description } : {}),
  ...extra,
  responses,
});

const modelFields = {
  model: str("Optional model/provider ID from `GET /api/v1/pricing-matrix`. Unknown values return 400."),
  provider: str("Alias of `model`."),
};

const schemas = {
  Error: obj({ error: str("Human-readable error message") }, ["error"]),
  AuthExchangeRequest: obj({ token: str("One-time login token from the Telegram bot's 🌐 Web UI Login link") }, ["token"]),
  TelegramLoginRequest: obj({ id: int("Telegram user ID"), first_name: str(), last_name: str(), username: str(), photo_url: str(), auth_date: int("Unix time of authentication"), hash: str("HMAC-SHA256 signature of the other fields, keyed with SHA-256(bot token)") }, ["id", "auth_date", "hash"]),
  AuthExchangeResponse: obj({ access_token: str("24-hour HMAC-SHA256 JWT (web session)"), expires_at: time() }, ["access_token", "expires_at"]),
  Client: obj(
    {
      id: int(),
      name: str(),
      material: str("Brand/business description"),
      goals: str(),
      platform: str("Primary platform, e.g. instagram, tiktok or linkedin"),
      language: str("Content language code"),
      status: str(),
      created_at: time(),
      instagram_connected: bool(),
      tiktok_connected: bool(),
      tiktok_token_expires_at: time(),
      tiktok_refresh_token_expires_at: time(),
      linkedin_connected: bool(),
      linkedin_token_expires_at: time(),
    },
    ["id", "name", "material", "goals", "platform", "language", "status", "created_at", "instagram_connected", "tiktok_connected"],
  ),
  ClientInput: obj({ name: str(), material: str(), goals: str(), platform: str(), language: str() }),
  ClientList: obj({ clients: arr(ref("Client")) }, ["clients"]),
  Integrations: obj({ contact_email: str(), contact_telegram: str(), tiktok_oauth_enabled: bool(), linkedin_oauth_enabled: bool(), bot_username: str() }),
  InstagramConnectRequest: obj({ account_id: str("Numeric Instagram Business account ID", { pattern: "^[0-9]+$" }), access_token: str("Long-lived Graph API token") }, ["account_id", "access_token"]),
  URLResponse: obj({ url: str(undefined, { format: "uri" }) }, ["url"]),
  PostVariation: obj(
    {
      caption: str("Generic caption (fallback)"),
      caption_instagram: str("Long, hashtag-heavy Instagram copy"),
      caption_tiktok: str("Short hook for TikTok"),
      caption_linkedin: str("Professional LinkedIn post: 2-line hook, short paragraphs, <=3000 chars"),
      hashtags: arr(str()),
      image_prompt: str(),
      cost_usd: num(),
    },
    ["caption", "hashtags"],
  ),
  PostIdeasRequest: obj({ client_id: int(), topic: str(), language: str(), ...modelFields }, ["client_id", "topic"]),
  PostIdeasResponse: obj({ variations: { type: "array", items: ref("PostVariation"), minItems: 3, maxItems: 3 } }, ["variations"]),
  ModifyPostIdeaRequest: obj(
    { client_id: int(), original_text: str("Serialized variation to modify"), instructions: str("Free-text change request"), language: str(), system_prompt: str("Ignored; accepted for compatibility"), ...modelFields },
    ["client_id", "original_text", "instructions"],
  ),
  ModifyPostIdeaResponse: obj({ variation: ref("PostVariation") }, ["variation"]),
  ContentSession: obj(
    {
      id: int(),
      client_id: int(),
      kind: str("Content Engine flow that produced the session", {
        enum: ["post_ideas", "newsjack", "roast", "bulk_plan", "standalone_media"],
      }),
      topic: str("Topic, trend input or draft copy"),
      instructions: str("Latest modification instructions, if any"),
      language: str(),
      status: str("`completed` once a variation was saved as a post draft", { enum: ["active", "completed"] }),
      variations: arr(ref("PostVariation")),
      metadata: {
        type: "object",
        description:
          "Per-kind payloads that do not fit the variations array: roast critique and draft input (critique, draft_text, image_data_url?, image_attached?, cost_usd?), plus an alternates history of variants replaced by post_modify.",
      },
      created_at: time(),
      updated_at: time(),
    },
    ["id", "client_id", "kind", "topic", "instructions", "language", "status", "variations", "metadata", "created_at", "updated_at"],
  ),
  ContentSessionList: obj(
    { sessions: arr(ref("ContentSession")), total: int("Total sessions for the client"), limit: { type: "integer" }, offset: { type: "integer" } },
    ["sessions", "total", "limit", "offset"],
  ),
  NewsjackRequest: obj({ client_id: int(), trend_input: str("Trending URL, tweet or headline (max 4000 chars used)"), language: str(), ...modelFields }, ["client_id", "trend_input"]),
  RoastRequest: obj(
    { client_id: int(), draft_text: str("Draft caption (≤ 6000 chars)"), image_base64: str("PNG/JPEG/WebP/GIF ≤ 10 MB, base64 or data: URI"), language: str(), model: str() },
    ["client_id"],
  ),
  RoastMultipart: obj({ client_id: int(), draft_text: str(), language: str(), model: str(), image: str(undefined, { format: "binary" }) }, ["client_id"]),
  RoastResponse: obj({ critique: str(), cost_usd: num(), session_id: int("Persisted kind=\"roast\" content session; omitted when persistence is unavailable") }, ["critique"]),
  BulkPlanRequest: obj(
    { client_id: int(), theme: str(), language: str(), count: { type: "integer", minimum: 10, maximum: 15, default: 12 }, model: str(), media_type: { type: "string", enum: ["text", "image", "video"], default: "image", description: "Format of every post; video renders each image into a video" }, with_images: { type: "boolean", deprecated: true, description: "Deprecated: false means media_type=text" } },
    ["client_id"],
  ),
  BulkPlanItem: obj({ post_draft_id: int(), caption: str(), scheduled_at: time(), image_id: int(), video_id: int(), error: str() }, ["post_draft_id", "caption"]),
  BulkPlanJob: obj(
    {
      job_id: str(),
      client_id: int(),
      status: str(undefined, { enum: ["running", "completed", "failed"] }),
      total: { type: "integer" },
      completed: { type: "integer" },
      failed: { type: "integer" },
      error: str(),
      items: arr(ref("BulkPlanItem")),
      created_at: time(),
      updated_at: time(),
    },
    ["job_id", "client_id", "status", "total", "completed", "failed", "items", "created_at", "updated_at"],
  ),
  Media: obj(
    {
      id: int(),
      client_id: int(),
      post_draft_id: int("Set once kept/attached to a draft"),
      image_id: int("Source image (videos only)"),
      provider: str("Generator, or `user_upload`"),
      prompt: str("Generation prompt"),
      variation_index: { type: "integer", description: "Wizard variation 0-2, or -1 for detached standalone media" },
      status: str("generating → cached (preview) → saved (kept), or failed", { enum: ["generating", "cached", "saved", "failed"] }),
      url: { type: ["string", "null"], description: "Authenticated `/api/v1/media/...` URL once cached. Never embeds an API token." },
      cost_usd: num(),
      created_at: time(),
    },
    ["id", "client_id", "variation_index", "status", "url", "created_at"],
  ),
  PostDraft: obj(
    {
      id: int(),
      client_id: int(),
      variation_index: { type: "integer" },
      caption: str(),
      caption_instagram: str(),
      caption_tiktok: str(),
      caption_linkedin: str(),
      hashtags: { type: ["array", "null"], items: str() },
      image_prompt: str(),
      cost_usd: num(),
      status: str("e.g. saved, scheduled, published"),
      created_at: time(),
      scheduled_at: time(),
      images: arr(ref("Media")),
      videos: arr(ref("Media")),
    },
    ["id", "client_id", "variation_index", "caption", "caption_instagram", "caption_tiktok", "caption_linkedin", "status", "created_at", "images", "videos"],
  ),
  PostList: obj({ posts: arr(ref("PostDraft")) }, ["posts"]),
  CreatePostRequest: obj(
    { client_id: int(), variation_index: { type: "integer" }, caption: str(), caption_instagram: str(), caption_tiktok: str(), caption_linkedin: str(), hashtags: arr(str()), image_prompt: str(), cost_usd: num() },
    ["client_id", "caption"],
  ),
  PublishRequest: obj({ platform: str("Unrecognized values fall back to instagram", { enum: ["instagram", "tiktok", "linkedin"], default: "instagram" }) }),
  PublishResponse: obj({ media_id: str("Platform media/publish ID") }, ["media_id"]),
  ScheduleRequest: obj({ scheduled_at: time("Must be in the future") }, ["scheduled_at"]),
  UploadMediaJSON: obj({ file_base64: str("Image (PNG/JPEG/WebP/GIF) or video (MP4/WebM) ≤ 50 MB; base64 or data: URI") }, ["file_base64"]),
  UploadMediaMultipart: obj({ file: str(undefined, { format: "binary" }) }, ["file"]),
  UploadedMedia: obj({ kind: str(undefined, { enum: ["image", "video"] }), image: ref("Media"), video: ref("Media") }, ["kind"]),
  GenerateImageRequest: obj({ client_id: int(), prompt: str(), variation_index: { type: "integer" }, language: str(), standalone: bool("Detached generation saved immediately (no variation)"), ...modelFields }, ["client_id", "prompt"]),
  EditImageJSON: obj(
    { client_id: int(), prompt: str(), images_base64: { type: "array", items: str(), minItems: 1, maxItems: 5, description: "PNG/JPEG/WebP/GIF ≤ 10 MB each; base64 or data: URIs" }, language: str(), model: str() },
    ["client_id", "prompt", "images_base64"],
  ),
  EditImageMultipart: obj(
    { client_id: int(), prompt: str(), language: str(), model: str(), image: { type: "array", items: str(undefined, { format: "binary" }), minItems: 1, maxItems: 5 } },
    ["client_id", "prompt", "image"],
  ),
  ImageList: obj({ images: arr(ref("Media")) }, ["images"]),
  VideoList: obj({ videos: arr(ref("Media")) }, ["videos"]),
  VideoProjectSegment: obj({ start: num("Clip-local start (seconds)"), end: num("Clip-local end (seconds)"), text: str() }, ["start", "end", "text"]),
  VideoProjectCaption: obj({ language: str(undefined, { enum: ["en", "es", "ru", "de"] }), label: str(), srt_url: str(), vtt_url: str(), is_source: bool("True when this is the detected spoken language") }, ["language", "label", "srt_url", "vtt_url", "is_source"]),
  VideoProjectShortRender: obj({ language: str(), label: str(), url: str() }, ["language", "label", "url"]),
  VideoProjectShort: obj(
    {
      index: { type: "integer", minimum: 0 },
      start: num("Start in the source video (seconds)"),
      end: num("End in the source video (seconds)"),
      duration: num(),
      title: str(),
      hook: str("Scroll-stopping opening line"),
      reason: str("Why the model picked this window"),
      score: num("Local score blending speech and audio/motion activity"),
      overlay_title: str("Title burned into the first ~3.5 s of the short, in the caption style"),
      overlay_titles: { type: "object", additionalProperties: str(), description: "Overlay title per caption language, used by language renders" },
      video_url: str(),
      poster_url: str(),
      renders: arr(ref("VideoProjectShortRender")),
    },
    ["index", "start", "end", "duration", "title", "hook", "reason", "score", "renders"],
  ),
  VideoProjectAnalysis: obj(
    { title: str(), summary: str(), hook: str(), tags: arr(str()), topics: arr(str()), language: str() },
    ["title", "summary", "hook", "tags", "topics", "language"],
  ),
  VideoShortsOptions: obj(
    {
      length: str("Target length range of every short", { enum: ["auto", "under_30s", "30s_1m", "1m_2m", "2m_3m"] }),
      count: { type: "integer", minimum: 0, maximum: 5, description: "Number of shorts; 0 means automatic" },
    },
    ["length", "count"],
  ),
  VideoProjectAssets: obj({
    poster_url: str(),
    contact_sheet_url: str("Grid of frames used for the AI analysis"),
    preview_url: str("Short burned-in captioned excerpt"),
    preview_seconds: num(),
    subtitled_url: str("Full-length MP4 with four selectable mov_text subtitle tracks"),
    source_url: str(),
  }),
  VideoProject: obj(
    {
      id: int(),
      client_id: int("Omitted when the project is not attached to a client"),
      title: str(),
      status: str(undefined, { enum: ["uploaded", "queued", "processing", "ready", "failed"] }),
      progress: { type: "integer", minimum: 0, maximum: 100, description: "Coarse progress used for polls" },
      source_filename: str(),
      source_size_bytes: int(),
      duration_seconds: num(),
      width: { type: "integer" },
      height: { type: "integer" },
      language: str("Detected spoken language (ISO 639-1)"),
      error_message: str(),
      charged_usd: num("What processing this video cost, billed when the upload was accepted"),
      refunded: bool("True when a permanently failed run credited the charge back"),
      created_at: time(),
      updated_at: time(),
      transcript: str("Full plain-text transcript (detail responses only)"),
      segments: arr(ref("VideoProjectSegment"), "Timed segments (detail responses only)"),
      captions: arr(ref("VideoProjectCaption")),
      analysis: ref("VideoProjectAnalysis"),
      shorts_options: ref("VideoShortsOptions"),
      shorts: arr(ref("VideoProjectShort")),
      assets: ref("VideoProjectAssets"),
      translation_errors: { type: "object", additionalProperties: str(), description: "Caption languages that fell back to the source text" },
    },
    ["id", "title", "status", "progress", "source_filename", "source_size_bytes", "duration_seconds", "width", "height", "language", "charged_usd", "refunded", "created_at", "updated_at", "captions", "analysis", "shorts_options", "shorts", "assets"],
  ),
  VideoProjectList: obj(
    {
      projects: arr(ref("VideoProject")),
      total: int(),
      price_per_minute_usd: num("Current per-minute rate, for estimates before an upload"),
    },
    ["projects", "total", "price_per_minute_usd"],
  ),
  VideoProjectCreateResponse: obj({ project: ref("VideoProject") }, ["project"]),
  VideoProjectUploadMultipart: obj(
    { file: str("Video file (MP4, MOV, M4V, WEBM, MKV, AVI or MPEG), up to 1 GB", { format: "binary" }), client_id: { type: "integer", format: "int64", description: "Optional client to attach the project to" } },
    ["file"],
  ),
  VideoProjectUpdateRequest: obj({ title: str("New title, max 140 characters") }, ["title"]),
  VideoUploadCreateRequest: obj(
    {
      filename: str("Original file name; its extension is kept and the base name becomes the project title"),
      size_bytes: int("Exact file size in bytes, up to `VIDEO_MAX_UPLOAD_MB` (1 GB by default)"),
      client_id: { type: ["integer", "null"], format: "int64", description: "Optional client (brand) to attach the video to" },
      shorts_length: str("Shorts length range: auto (default, 18-60 s), under_30s (12-30 s), 30s_1m (30-60 s), 1m_2m (62-120 s, TikTok monetization) or 2m_3m (122-180 s)", { enum: ["auto", "under_30s", "30s_1m", "1m_2m", "2m_3m"] }),
      shorts_count: { type: "integer", minimum: 0, maximum: 5, description: "Number of shorts, 1-5; 0 or omitted means automatic (about one per 90 s, max 5)" },
    },
    ["filename", "size_bytes"],
  ),
  VideoUpload: obj(
    {
      id: str("Upload ID (32 hex characters)"),
      client_id: { type: ["integer", "null"], format: "int64" },
      filename: str(),
      size_bytes: int("Declared file size"),
      received_bytes: int("Bytes stored so far; send the next chunk at this offset"),
      chunk_size_bytes: int("Largest accepted chunk (8 MiB)"),
      created_at: time(),
      updated_at: time("When data was last written"),
      complete: bool("True when received_bytes equals size_bytes"),
      progress: num("received_bytes / size_bytes (0-1)"),
      shorts_options: ref("VideoShortsOptions"),
    },
    ["id", "client_id", "filename", "size_bytes", "received_bytes", "chunk_size_bytes", "created_at", "updated_at", "complete", "progress", "shorts_options"],
  ),
  VideoShortRenderRequest: obj({ language: str(undefined, { enum: ["en", "es", "ru", "de"] }) }, ["language"]),
  GenerateVideoRequest: obj(
    {
      image_id: int("Existing generated image to animate; omit when sending source media"),
      client_id: int("Required when image_id is omitted"),
      prompt: str("Motion prompt; defaults to the standard cinematic motion prompt"),
      negative_prompt: str("Motion to avoid"),
      language: str(),
      duration_seconds: { type: "integer", minimum: 5, maximum: 30, multipleOf: 5 },
      standalone: bool("Detached generation (no post variation)"),
      source_base64: str("Source image/video ≤ 50 MB, base64 or data: URI"),
      source_type: str(undefined, { enum: ["image", "video"], default: "image" }),
      ...modelFields,
    },
    [],
  ),
  GenerateVideoMultipart: obj({
    image_id: { type: "integer", format: "int64" },
    client_id: { type: "integer", format: "int64" },
    prompt: str(),
    negative_prompt: str(),
    language: str(),
    duration_seconds: { type: "integer" },
    standalone: str(),
    source_type: str(undefined, { enum: ["image", "video"] }),
    source: str(undefined, { format: "binary" }),
  }),
  KeepRequest: obj({ post_draft_id: int("Omit/0 creates a new draft from the media prompt for standalone media") }),
  UpdateDraftTextRequest: obj(
    { caption: str(), caption_instagram: str(), caption_tiktok: str(), caption_linkedin: str(), hashtags: arr(str()) },
  ),
  RewriteDraftTextRequest: obj({ instructions: str("Free-text change request"), language: str(), ...modelFields }, ["instructions"]),
  RegenerateMediaRequest: obj({ ...modelFields }),
  ContentPlanSlot: obj(
    {
      index: { type: "integer" },
      scheduled_at: time(),
      kind: str(undefined, { enum: ["text", "image", "video"] }),
      generated: bool(),
      keep: bool(),
      caption: str(),
      caption_instagram: str(),
      caption_tiktok: str(),
      caption_linkedin: str(),
      hashtags: arr(str()),
      image_prompt: str(),
      cost_usd: num(),
      post_draft_id: int("Set once the slot has been saved"),
      image_id: int(),
      video_id: int(),
      error: str(),
      media_ready: bool("True when uploaded or generated media is attached"),
      uploaded_media: bool("Slot uses user-uploaded media instead of generating it"),
      uploaded_image: bool("An image was uploaded for this slot"),
      uploaded_video: bool("A video was uploaded for this slot"),
    },
    ["index", "scheduled_at", "kind", "generated", "keep", "caption", "hashtags", "media_ready", "uploaded_media", "uploaded_image", "uploaded_video"],
  ),
  ContentPlan: obj(
    {
      id: str(),
      client_id: int(),
      client_name: str(),
      days: { type: "integer", enum: [7, 14, 30] },
      posts_per_day: { type: "integer", enum: [1, 2, 3] },
      kind: str(undefined, { enum: ["text", "image", "video"] }),
      theme: str(),
      master_plan: str(),
      language: str(),
      model: str(),
      status: str(undefined, { enum: ["draft", "saving", "saved"] }),
      busy: bool("A generation or save is running"),
      slots: arr(ref("ContentPlanSlot")),
      saved: int("Slots already saved as drafts"),
      failed: int("Slots that failed to save"),
      created_at: time(),
      updated_at: time(),
    },
    ["id", "client_id", "days", "posts_per_day", "kind", "language", "status", "busy", "slots", "saved", "failed", "created_at", "updated_at"],
  ),
  ContentPlanList: obj({ plans: arr(ref("ContentPlan")) }, ["plans"]),
  ContentPlanRequest: obj(
    { client_id: int(), days: { type: "integer", enum: [7, 14, 30] }, posts_per_day: { type: "integer", enum: [1, 2, 3] }, kind: str(undefined, { enum: ["text", "image", "video"] }), theme: str(), master_plan: str(), language: str(), ...modelFields },
    ["client_id", "days", "posts_per_day"],
  ),
  ContentPlanGenerateRequest: obj({ slot_indexes: arr({ type: "integer" }, "Omit/empty = every ungenerated slot") }),
  ContentPlanSlotPatchRequest: obj({ caption: str(), kind: str(undefined, { enum: ["text", "image", "video"] }), keep: bool() }),
  ContentPlanSaveRequest: obj({ with_media: bool("Generate media for slots without uploads (default true)") }),
  ContentPlanSaveResponse: obj({ plan: ref("ContentPlan"), saved: { type: "integer" }, failed: { type: "integer" } }, ["plan", "saved", "failed"]),
  Me: obj(
    { id: int(), telegram_id: int(), username: str(), first_name: str(), is_admin: bool(), credit_balance_usd: num(), timezone: str("IANA timezone, default UTC"), preferred_language: str(undefined, { enum: ["en", "es", "ru", "de"] }) },
    ["id", "telegram_id", "is_admin", "credit_balance_usd", "timezone", "preferred_language"],
  ),
  UpdateSettingsRequest: obj({ timezone: str("IANA timezone"), preferred_language: str(undefined, { enum: ["en", "es", "ru", "de"] }) }),
  SettingsOptions: obj({ timezones: arr(obj({ id: str(), label: str() })), languages: arr(obj({ code: str(), name: str() })) }, ["timezones", "languages"]),
  CreateAPITokenRequest: obj({ name: str("1–100 characters", { minLength: 1, maxLength: 100 }), expires_at: time("Optional; must be in the future. Omit for a non-expiring token.", true) }, ["name"]),
  APIToken: obj(
    { id: int(), name: str(), prefix: str("Display prefix: `smm_live_` + first 8 random hex chars", { examples: ["smm_live_1a2b3c4d"] }), expires_at: time(undefined, true), last_used_at: time("Updated asynchronously, at most once per minute", true), created_at: time() },
    ["id", "name", "prefix", "expires_at", "last_used_at", "created_at"],
  ),
  CreatedAPIToken: {
    allOf: [
      ref("APIToken"),
      obj({ raw_token: str("The full secret. Returned ONLY in this response; it cannot be retrieved again.", { pattern: "^smm_live_[0-9a-f]{64}$" }) }, ["raw_token"]),
    ],
  },
  APITokenList: obj({ tokens: arr(ref("APIToken")) }, ["tokens"]),
  UsageKind: obj({ kind: str(undefined, { enum: ["text", "image", "video"] }), count: int(), cost_usd: num() }),
  UsagePeriod: obj({ total_usd: num(), by_kind: arr(ref("UsageKind")) }),
  Usage: obj(
    { total_usd: num(), by_kind: arr(ref("UsageKind")), periods: obj({ day: ref("UsagePeriod"), week: ref("UsagePeriod"), month: ref("UsagePeriod"), total: ref("UsagePeriod") }) },
    ["total_usd", "by_kind", "periods"],
  ),
  ModelPrice: obj({ provider: str(), label: str(), markup_percent: num(), estimated_cost_usd: num() }),
  VideoModelPrice: {
    allOf: [ref("ModelPrice"), obj({ price_per_second_usd: num(), per_input_image_usd: num(), min_duration_seconds: { type: "integer" }, max_duration_seconds: { type: "integer" }, duration_step_seconds: { type: "integer" } })],
  },
  PricingMatrix: obj({ text: arr(ref("ModelPrice")), image: arr(ref("ModelPrice")), video: arr(ref("VideoModelPrice")) }, ["text", "image", "video"]),
  Referral: obj({
    code: str(),
    link: str(),
    referred_count: int(),
    total_earned_usd: num(),
    share_percent: num(),
    signup_bonus_usd: num(),
    referred_bonus_usd: num(),
    models: arr(obj({ provider: str(), kind: str(), label: str(), markup_percent: num(), referrer_percent: num(), earned_usd: num() })),
    withdrawals_enabled: bool(),
    available_usd: num(),
    reserved_usd: num(),
    min_redeem_usd: num(),
  }),
  RedeemReferralRequest: obj({ amount_usd: num("≤ 0 redeems everything available") }),
  RedeemReferralResponse: obj({ redeemed_usd: num() }, ["redeemed_usd"]),
  AdminUser: obj({ id: int(), telegram_id: int(), username: str(), first_name: str(), role: str(), credit_balance_usd: num(), spent_usd: num() }),
  AdminUserList: obj({ users: arr(ref("AdminUser")), total: int(), page: { type: "integer" }, page_size: { type: "integer" } }, ["users", "total", "page", "page_size"]),
  SetCreditRequest: obj({ credit_usd: num("New remaining credit balance in USD") }, ["credit_usd"]),
  SetRoleRequest: obj({ role: str("New role", { enum: ["user", "admin"] }) }, ["role"]),
  AIAskRequest: obj({ text: str("What you want the agent to do or check") }, ["text"]),
  AIDecisionRequest: obj({ approve: bool("true to run the pending action, false to reject it") }, ["approve"]),
  AIMessage: obj({
    id: int("Message ID"),
    role: str("user or assistant", { enum: ["user", "assistant"] }),
    content: str("Message text"),
  }, ["id", "role", "content"]),
  AIPendingAction: obj({
    id: int("Action ID to pass to /ai/console/actions/{id}"),
    tool: str("Tool name"),
    prompt: str("Exactly what will run, for the human to approve"),
  }, ["id", "prompt"]),
  AIConsoleState: obj({
    model: str("Model backing the agent"),
    messages: arr(ref("AIMessage")),
    pending: ref("AIPendingAction"),
  }, ["model", "messages"]),
  AIReply: obj({
    text: str("Agent reply"),
    pending: ref("AIPendingAction"),
  }, ["text"]),
};

const errorResponse = (description) => ({ description, ...json(ref("Error")) });
const responses = {
  BadRequest: errorResponse("Bad request: invalid JSON, missing/invalid fields, unsupported media type or past `scheduled_at`."),
  Unauthorized: errorResponse("Missing, malformed, expired or revoked JWT/API token (or an API token sent via `?access_token=`)."),
  PaymentRequired: errorResponse("Insufficient credit for the estimated (markup-applied) cost."),
  Forbidden: errorResponse("Resource owned by another user, admin-only route, or an API token used on a session-only route."),
  NotFound: errorResponse("Resource not found."),
  Conflict: errorResponse("The post draft is already published."),
  PayloadTooLarge: errorResponse("Upload exceeds the size limit."),
  TooManyRequests: errorResponse("Too many video projects are already waiting or processing for this user."),
  UnprocessableEntity: errorResponse("Cannot publish/schedule: missing platform credentials, no attached media (TikTok publishing needs a video; LinkedIn accepts text-only posts), or publishing/scheduling not configured on the server."),
  NotImplemented: errorResponse("Feature not configured on this server."),
  InternalError: errorResponse("Unexpected server error."),
};

const T = { auth: "Authentication", tokens: "API tokens", clients: "Clients", content: "Content engine", posts: "Post drafts", images: "Images", videos: "Videos", videoStudio: "Video Studio", media: "Media streaming", account: "Account", admin: "Admin", ai: "AI console", system: "System" };

const TAG_DESCRIPTIONS = {
  [T.auth]: "Web session login via the Telegram bot's one-time link.",
  [T.tokens]: "Create, list and revoke personal API tokens (session JWT only).",
  [T.clients]: "Brands/businesses you manage, plus Instagram/TikTok/LinkedIn connections.",
  [T.content]: "AI post ideas, modifications, ⚡ newsjacking, 🔥 roasts and 🗓 bulk monthly planning.",
  [T.posts]: "Saved post drafts: media uploads, publishing and scheduling.",
  [T.images]: "Asynchronous AI image generation and photo editing.",
  [T.videos]: "Asynchronous AI image-to-video generation.",
  [T.videoStudio]: "Long-form video uploads with automatic multi-language captions and extracted vertical shorts.",
  [T.media]: "Authenticated streaming of generated/uploaded media bytes.",
  [T.account]: "Profile, settings, usage, pricing and referrals.",
  [T.admin]: "Admin-only user and credit management.",
  [T.system]: "Operational endpoints.",
};

const paths = {
  "/api/v1/healthz": {
    get: op(T.system, "getHealth", "Health check", undefined, { 200: ok("Server is up", obj({ status: str(undefined, { const: "ok" }) })) }, { security: [] }),
  },
  "/api/v1/auth/exchange": {
    post: op(T.auth, "exchangeLoginToken", "Exchange a one-time login token for a session JWT", "Redeems the one-time token from the Telegram bot's login link exactly once and returns a 24-hour web session JWT.", {
      200: ok("Session JWT", ref("AuthExchangeResponse")),
      400: res("BadRequest"),
      401: res("Unauthorized"),
      500: res("InternalError"),
    }, { security: [], requestBody: body(ref("AuthExchangeRequest")) }),
  },
  "/api/v1/auth/telegram": {
    post: op(T.auth, "telegramWidgetLogin", "Sign in with the Telegram Login Widget", "Verifies the widget's signed payload (HMAC with the bot token, auth_date under 1 hour old) and returns a 24-hour web session JWT. The user must already have started the bot.", {
      200: ok("Session JWT", ref("AuthExchangeResponse")),
      400: res("BadRequest"),
      401: res("Unauthorized"),
      500: res("InternalError"),
      501: res("NotImplemented"),
    }, { security: [], requestBody: body(ref("TelegramLoginRequest")) }),
  },
  "/api/v1/settings/tokens": {
    get: op(T.tokens, "listAPITokens", "List API tokens", "Session JWT only. Never includes the raw token or its hash.", { 200: ok("Tokens", ref("APITokenList")), 403: res("Forbidden"), 501: res("NotImplemented"), ...COMMON }, { security: SESSION_ONLY }),
    post: op(
      T.tokens,
      "createAPIToken",
      "Create an API token",
      "Session JWT only (an API token gets 403, so a leaked token cannot mint more). Max 25 tokens per user. **`raw_token` is returned only in this response** (with `Cache-Control: no-store`).",
      { 201: ok("Token created", ref("CreatedAPIToken")), 400: res("BadRequest"), 403: res("Forbidden"), 501: res("NotImplemented"), ...COMMON },
      { security: SESSION_ONLY, requestBody: body(ref("CreateAPITokenRequest")) },
    ),
  },
  "/api/v1/settings/tokens/{id}": {
    delete: op(T.tokens, "revokeAPIToken", "Revoke an API token", "Session JWT only. The token stops working immediately.", { 204: ok("Revoked"), 400: res("BadRequest"), 403: res("Forbidden"), 404: res("NotFound"), 501: res("NotImplemented"), ...COMMON }, {
      security: SESSION_ONLY,
      parameters: [idParam("API token ID")],
    }),
  },
  "/api/v1/clients": {
    get: op(T.clients, "listClients", "List clients", undefined, { 200: ok("Clients", ref("ClientList")), ...COMMON }),
    post: op(T.clients, "createClient", "Create a client", undefined, { 201: ok("Created", ref("Client")), 400: res("BadRequest"), ...COMMON }, { requestBody: body(ref("ClientInput")) }),
  },
  "/api/v1/clients/{id}": {
    parameters: [idParam("Client ID")],
    get: op(T.clients, "getClient", "Get a client", undefined, { 200: ok("Client", ref("Client")), ...OWNED }),
    put: op(T.clients, "updateClient", "Update a client", "Partial update: blank fields keep their value.", { 200: ok("Updated", ref("Client")), ...OWNED }, { requestBody: body(ref("ClientInput")) }),
    delete: op(T.clients, "deleteClient", "Delete a client", undefined, { 204: ok("Deleted"), ...OWNED }),
  },
  "/api/v1/clients/{id}/content-sessions": {
    get: op(T.content, "listContentSessions", "List a client's content sessions", "Newest first. Each session holds the generated variations from a post-ideas or newsjack run, or the critique metadata from a roast.", { 200: ok("Sessions", ref("ContentSessionList")), ...OWNED }, {
      parameters: [
        idParam("Client ID"),
        {
          name: "kind",
          in: "query",
          required: false,
          description: "Restrict to one Content Engine flow: post_ideas, newsjack, roast, bulk_plan or standalone_media",
          schema: { type: "string", enum: ["post_ideas", "newsjack", "roast", "bulk_plan", "standalone_media"] },
        },
        { name: "limit", in: "query", required: false, description: "Page size (default 20, max 100)", schema: { type: "integer", minimum: 0, maximum: 100, default: 20 } },
        { name: "offset", in: "query", required: false, description: "Items to skip", schema: { type: "integer", minimum: 0, default: 0 } },
      ],
    }),
  },
  "/api/v1/clients/{id}/content-sessions/{sessionID}": {
    get: op(T.content, "getContentSession", "Get one content session", "Use this to open a session that is older than the newest page returned by the list endpoint (which is capped at 100 per page).", { 200: ok("Session", ref("ContentSession")), ...OWNED }, {
      parameters: [
        idParam("Client ID"),
        { name: "sessionID", in: "path", required: true, description: "Content session ID", schema: { type: "integer", format: "int64" } },
      ],
    }),
  },
  "/api/v1/clients/{id}/instagram": {
    put: op(T.clients, "connectInstagram", "Store Instagram Graph API credentials", "Stores the numeric Instagram Business/Creator account ID and a long-lived Meta Graph API access token (about 60 days). Returns 400 when `account_id` is blank or non-numeric. Setup guide: /docs/platforms/instagram.", { 200: ok("Updated client", ref("Client")), ...OWNED }, { parameters: [idParam("Client ID")], requestBody: body(ref("InstagramConnectRequest")) }),
  },
  "/api/v1/clients/{id}/tiktok/authorize": {
    post: op(T.clients, "authorizeTikTok", "Start TikTok Login Kit OAuth", "Returns the TikTok authorization URL to redirect the user to. The callback stores the open_id and tokens (the refresh token lasts about 365 days) and redirects to the web UI with `?tiktok=connected|failed&client_id={id}`. Returns 501 when TikTok OAuth is not configured. Setup guide: /docs/platforms/tiktok.", { 200: ok("Authorization URL", ref("URLResponse")), 501: res("NotImplemented"), ...OWNED }, { parameters: [idParam("Client ID")] }),
  },
  "/api/v1/clients/{id}/linkedin/authorize": {
    post: op(T.clients, "authorizeLinkedIn", "Start LinkedIn OAuth", "Returns the authorization URL (scopes openid, profile, email, w_member_social) to redirect the user to. The callback at `GET /oauth/linkedin/callback` stores the 60-day token, notifies Telegram and redirects to the web UI with `?linkedin=connected|failed&client_id={id}`. LinkedIn tokens cannot be refreshed, so reconnect before `linkedin_token_expires_at`. Returns 501 when LinkedIn OAuth is not configured. Setup guide: /docs/platforms/linkedin.", { 200: ok("Authorization URL", ref("URLResponse")), 501: res("NotImplemented"), ...OWNED }, { parameters: [idParam("Client ID")] }),
  },
  "/api/v1/integrations": {
    get: op(T.clients, "getIntegrations", "Integration/contact settings", "Returns the operator contact details and whether TikTok and LinkedIn OAuth are enabled on this server, so clients know which connection flows are available.", { 200: ok("Integrations", ref("Integrations")), ...COMMON }),
  },
  "/api/v1/llm/post-ideas": {
    post: op(T.content, "generatePostIdeas", "Generate 3 post variations", undefined, { 200: ok("Variations", ref("PostIdeasResponse")), ...GENERATION }, { requestBody: body(ref("PostIdeasRequest")) }),
  },
  "/api/v1/llm/post-ideas/modify": {
    post: op(T.content, "modifyPostIdea", "Modify one variation with free-text instructions", undefined, { 200: ok("Modified variation", ref("ModifyPostIdeaResponse")), ...GENERATION }, { requestBody: body(ref("ModifyPostIdeaRequest")) }),
  },
  "/api/v1/llm/newsjack-ideas": {
    post: op(T.content, "generateNewsjackIdeas", "⚡ Newsjack: adapt a trend into 3 on-brand posts", "Public URLs in `trend_input` are fetched server-side for context.", { 200: ok("Variations", ref("PostIdeasResponse")), ...GENERATION }, {
      requestBody: body(ref("NewsjackRequest")),
    }),
  },
  "/api/v1/llm/roast": {
    post: op(T.content, "roastDraft", "🔥 Roast my draft (audience simulator)", "At least one of text/image is required.", { 200: ok("Critique", ref("RoastResponse")), 413: res("PayloadTooLarge"), ...GENERATION }, {
      requestBody: { required: true, content: { "application/json": { schema: ref("RoastRequest") }, "multipart/form-data": { schema: ref("RoastMultipart") } } },
    }),
  },
  "/api/v1/posts/bulk-plan": {
    post: op(T.content, "startBulkPlan", "🗓 One-click month: plan, write, illustrate and schedule 10–15 posts", "Returns 202 with a `Location` header to poll.", {
      202: { description: "Job started", headers: { Location: { schema: str(), description: "/api/v1/posts/bulk-plan/{job_id}" } }, ...json(ref("BulkPlanJob")) },
      ...GENERATION,
    }, { requestBody: body(ref("BulkPlanRequest")) }),
  },
  "/api/v1/posts/bulk-plan/{job_id}": {
    get: op(T.content, "getBulkPlan", "Poll a bulk-plan job", "Jobs are kept in memory for 24 h and only visible to their owner.", { 200: ok("Job", ref("BulkPlanJob")), 404: res("NotFound"), ...COMMON }, {
      parameters: [{ name: "job_id", in: "path", required: true, schema: str() }],
    }),
  },
  "/api/v1/content-plans": {
    get: op(T.content, "listContentPlans", "List in-memory content plans", "Plans are kept for 24 h after saving and are only visible to their owner.", { 200: ok("Plans", ref("ContentPlanList")), ...COMMON }),
    post: op(T.content, "createContentPlan", "🗓 Create a 7/14/30-day content plan", "Builds slots at the bot's default local posting hours; generate text and save them as scheduled drafts.", { 201: ok("Created", ref("ContentPlan")), ...GENERATION }, {
      requestBody: body(ref("ContentPlanRequest")),
    }),
  },
  "/api/v1/content-plans/{id}": {
    get: op(T.content, "getContentPlan", "Get a content plan", undefined, { 200: ok("Plan", ref("ContentPlan")), 404: res("NotFound"), ...COMMON }, {
      parameters: [{ name: "id", in: "path", required: true, schema: str() }],
    }),
    delete: op(T.content, "deleteContentPlan", "Discard a content plan", undefined, { 204: ok("Deleted"), 404: res("NotFound"), ...COMMON }, {
      parameters: [{ name: "id", in: "path", required: true, schema: str() }],
    }),
  },
  "/api/v1/content-plans/{id}/generate": {
    post: op(T.content, "generateContentPlan", "Generate captions for plan slots", "One LLM call per up-to-3 slots; credit is checked per call. Poll `GET /api/v1/content-plans/{id}` if the request is slow.", { 200: ok("Updated plan", ref("ContentPlan")), ...GENERATION }, {
      parameters: [{ name: "id", in: "path", required: true, schema: str() }],
      requestBody: body(ref("ContentPlanGenerateRequest")),
    }),
  },
  "/api/v1/content-plans/{id}/slots/{index}": {
    patch: op(T.content, "updateContentPlanSlot", "Edit a plan slot's caption, format or keep flag", "A hand-written caption is used on every platform.", { 200: ok("Updated plan", ref("ContentPlan")), ...OWNED }, {
      parameters: [
        { name: "id", in: "path", required: true, schema: str() },
        { name: "index", in: "path", required: true, schema: { type: "integer", minimum: 0 } },
      ],
      requestBody: body(ref("ContentPlanSlotPatchRequest")),
    }),
  },
  "/api/v1/content-plans/{id}/slots/{index}/media": {
    post: op(T.content, "uploadContentPlanSlotMedia", "Upload an image/video for a plan slot", "Attached as-is when the plan is saved.", {
      200: ok("Updated plan", ref("ContentPlan")),
      413: res("PayloadTooLarge"),
      ...OWNED,
    }, {
      parameters: [
        { name: "id", in: "path", required: true, schema: str() },
        { name: "index", in: "path", required: true, schema: { type: "integer", minimum: 0 } },
      ],
      requestBody: { required: true, content: { "multipart/form-data": { schema: ref("UploadMediaMultipart") }, "application/json": { schema: ref("UploadMediaJSON") } } },
    }),
  },
  "/api/v1/content-plans/{id}/save": {
    post: op(T.content, "saveContentPlan", "Save kept slots as scheduled post drafts", "With `with_media: true` (default) media is generated for slots without uploads; text-only slots still schedule. Requires the job queue.", {
      200: ok("Save result", ref("ContentPlanSaveResponse")),
      422: res("UnprocessableEntity"),
      ...GENERATION,
    }, {
      parameters: [{ name: "id", in: "path", required: true, schema: str() }],
      requestBody: body(ref("ContentPlanSaveRequest")),
    }),
  },
  "/api/v1/posts": {
    get: op(T.posts, "listPosts", "List post drafts with nested media", undefined, { 200: ok("Posts", ref("PostList")), ...OWNED }, { parameters: [queryClientID] }),
    post: op(T.posts, "createPost", "Save a variation as a post draft", undefined, { 201: ok("Created", ref("PostDraft")), ...OWNED }, { requestBody: body(ref("CreatePostRequest")) }),
  },
  "/api/v1/posts/{id}": {
    parameters: [idParam("Post draft ID")],
    get: op(T.posts, "getPost", "Get a post draft", undefined, { 200: ok("Post", ref("PostDraft")), ...OWNED }),
    put: op(T.posts, "updatePost", "Edit a draft's text", "Published drafts return 409.", { 200: ok("Updated", ref("PostDraft")), 409: res("Conflict"), ...OWNED }, { requestBody: body(ref("UpdateDraftTextRequest")) }),
    delete: op(T.posts, "deletePost", "Delete a post draft", undefined, { 204: ok("Deleted"), ...OWNED }),
  },
  "/api/v1/posts/{id}/text/rewrite": {
    post: op(T.posts, "rewritePostText", "✏️ Rewrite a draft's text with AI", "Uses the draft's original text provider unless `model` is given.", { 200: ok("Updated", ref("PostDraft")), 409: res("Conflict"), ...GENERATION }, {
      parameters: [idParam("Post draft ID")],
      requestBody: body(ref("RewriteDraftTextRequest")),
    }),
  },
  "/api/v1/posts/{id}/media/regenerate": {
    post: op(T.posts, "regeneratePostMedia", "🎨 Replace a draft's media with a new AI image (async)", "Generates from `image_prompt` (falling back to the caption) and replaces the attached media.", { 202: ok("Generation started", ref("Media")), 409: res("Conflict"), ...GENERATION }, {
      parameters: [idParam("Post draft ID")],
      requestBody: body(ref("RegenerateMediaRequest")),
    }),
  },
  "/api/v1/posts/{id}/publish": {
    post: op(T.posts, "publishPost", "Publish now to Instagram, TikTok or LinkedIn", "Picks the platform-specific caption, falling back to `caption`.", {
      200: ok("Published", ref("PublishResponse")),
      409: res("Conflict"),
      422: res("UnprocessableEntity"),
      ...OWNED,
    }, { parameters: [idParam("Post draft ID")], requestBody: body(ref("PublishRequest")) }),
  },
  "/api/v1/posts/{id}/schedule": {
    post: op(
      T.posts,
      "schedulePost",
      "Schedule for later publishing",
      "Publishes to Instagram, or TikTok/LinkedIn for clients connected only to those (LinkedIn fires at the exact UTC time, as it has no native scheduling API). Credentials and media are validated up front (422); a past time returns 400. The token owner's Telegram chat is notified when the job runs.",
      { 204: ok("Scheduled"), 409: res("Conflict"), 422: res("UnprocessableEntity"), ...OWNED },
      { parameters: [idParam("Post draft ID")], requestBody: body(ref("ScheduleRequest")) },
    ),
  },
  "/api/v1/posts/{id}/media": {
    post: op(T.posts, "uploadPostMedia", "Upload your own image/video to a draft", "Type is detected from bytes. Attached immediately (`status: saved`, `provider: user_upload`, free).", {
      201: ok("Uploaded", ref("UploadedMedia")),
      413: res("PayloadTooLarge"),
      ...OWNED,
    }, {
      parameters: [idParam("Post draft ID")],
      requestBody: { required: true, content: { "multipart/form-data": { schema: ref("UploadMediaMultipart") }, "application/json": { schema: ref("UploadMediaJSON") } } },
    }),
  },
  "/api/v1/images": {
    get: op(T.images, "listImages", "List generated images", undefined, { 200: ok("Images", ref("ImageList")), ...OWNED }, { parameters: [queryClientID] }),
    post: op(T.images, "generateImage", "Generate an image (async)", "Returns 202 with `status: generating`; poll `GET /api/v1/images/{id}` every ~3 s.", { 202: ok("Generation started", ref("Media")), ...GENERATION }, {
      requestBody: body(ref("GenerateImageRequest")),
    }),
  },
  "/api/v1/images/edit": {
    post: op(T.images, "editImage", "Edit or generate from 1–5 photos (async)", "REST equivalent of the bot's photo-edit flow. Poll like `/images`.", { 202: ok("Generation started", ref("Media")), 413: res("PayloadTooLarge"), ...GENERATION }, {
      requestBody: { required: true, content: { "multipart/form-data": { schema: ref("EditImageMultipart") }, "application/json": { schema: ref("EditImageJSON") } } },
    }),
  },
  "/api/v1/images/{id}": {
    get: op(T.images, "getImage", "Get/poll an image", undefined, { 200: ok("Image", ref("Media")), ...OWNED }, { parameters: [idParam("Image ID")] }),
  },
  "/api/v1/images/{id}/keep": {
    post: op(T.images, "keepImage", "Attach an image to a draft", undefined, { 204: ok("Kept"), ...OWNED }, { parameters: [idParam("Image ID")], requestBody: body(ref("KeepRequest")) }),
  },
  "/api/v1/images/{id}/discard": {
    post: op(T.images, "discardImage", "Discard an image", undefined, { 204: ok("Discarded"), ...OWNED }, { parameters: [idParam("Image ID")] }),
  },
  "/api/v1/videos": {
    get: op(T.videos, "listVideos", "List generated videos", undefined, { 200: ok("Videos", ref("VideoList")), ...OWNED }, { parameters: [queryClientID] }),
    post: op(T.videos, "generateVideo", "Generate a video from an image or uploaded source (async)", "Provide `image_id`, or `client_id` plus a source image/video. Can take ~3 minutes; poll `GET /api/v1/videos/{id}` every ~5 s.", { 202: ok("Generation started", ref("Media")), 501: res("NotImplemented"), ...GENERATION }, {
      requestBody: { required: true, content: { "application/json": { schema: ref("GenerateVideoRequest") }, "multipart/form-data": { schema: ref("GenerateVideoMultipart") } } },
    }),
  },
  "/api/v1/videos/{id}": {
    get: op(T.videos, "getVideo", "Get/poll a video", undefined, { 200: ok("Video", ref("Media")), ...OWNED }, { parameters: [idParam("Video ID")] }),
  },
  "/api/v1/videos/{id}/keep": {
    post: op(T.videos, "keepVideo", "Attach a video to a draft", undefined, { 204: ok("Kept"), ...OWNED }, { parameters: [idParam("Video ID")], requestBody: body(ref("KeepRequest")) }),
  },
  "/api/v1/videos/{id}/discard": {
    post: op(T.videos, "discardVideo", "Discard a video", undefined, { 204: ok("Discarded"), ...OWNED }, { parameters: [idParam("Video ID")] }),
  },
  "/api/v1/video-projects": {
    get: op(T.videoStudio, "listVideoProjects", "List your video projects", "Newest first. Poll while `status` is `queued` or `processing`.", { 200: ok("Projects", ref("VideoProjectList")), ...OWNED }, {
      parameters: [
        { name: "client_id", in: "query", schema: { type: "integer", format: "int64" }, description: "Optional client filter" },
        { name: "limit", in: "query", schema: { type: "integer", minimum: 1, maximum: 100, default: 50 } },
        { name: "offset", in: "query", schema: { type: "integer", minimum: 0 } },
      ],
    }),
    post: op(T.videoStudio, "createVideoProject", "Upload a long video and start the caption/shorts pipeline", "Accepts a multipart video upload (up to `VIDEO_MAX_UPLOAD_MB`, 1 GB by default) in a single request. The file part is streamed straight to disk, so memory use does not grow with file size. For large files prefer the resumable `POST /api/v1/video-uploads` flow: a single request can be cut short by a proxy, and an upload that stops sending data for 60 s gets 408. Returns 202 when the upload is stored; processing then runs in a single background worker, checkpointing transcript, four translated caption tracks, a full MP4 with subtitle tracks, and one to five vertical shorts (length and count set by `shorts_length`/`shorts_count`, automatic by default; each opens with a title overlay). Poll `GET /api/v1/video-projects/{id}` every ~5 s and read `progress` (0-100) plus `stage` for the current step. At most 2 projects per user may be uploaded/queued/processing at once; further uploads get 429.", {
      202: ok("Upload accepted", ref("VideoProjectCreateResponse")),
      413: res("PayloadTooLarge"),
      429: res("TooManyRequests"),
      501: res("NotImplemented"),
      ...OWNED,
    }, {
      parameters: [
        { name: "client_id", in: "query", schema: { type: "integer", format: "int64" }, description: "Optional client (brand) to attach the video to" },
        { name: "shorts_length", in: "query", schema: { type: "string", enum: ["auto", "under_30s", "30s_1m", "1m_2m", "2m_3m"], default: "auto" }, description: "Shorts length range; 1m_2m clears TikTok's > 1 min monetization rule" },
        { name: "shorts_count", in: "query", schema: { type: "integer", minimum: 0, maximum: 5, default: 0 }, description: "Number of shorts; 0 means automatic" },
      ],
      requestBody: { required: true, content: { "multipart/form-data": { schema: ref("VideoProjectUploadMultipart") } } },
    }),
  },
  "/api/v1/video-uploads": {
    post: op(T.videoStudio, "startVideoUpload", "Start a resumable (chunked) video upload", "Recommended for anything larger than a few MB, and what the web app uses: a single large request can be cut short by proxies (the web app's `/api/v1` proxy forwards at most 10 MB of a body). The size limit, client ownership, shorts options and the 2-projects-per-user processing limit are all checked here, before any video data is sent. Send the bytes with `PATCH /api/v1/video-uploads/{id}`, then call `/complete`. A user keeps at most 3 unfinished uploads (starting another discards the oldest), and uploads that receive no data for 24 hours are deleted.", {
      201: ok("Upload started", ref("VideoUpload")),
      413: res("PayloadTooLarge"),
      429: res("TooManyRequests"),
      501: res("NotImplemented"),
      ...OWNED,
    }, { requestBody: body(ref("VideoUploadCreateRequest")) }),
  },
  "/api/v1/video-uploads/{id}": {
    get: op(T.videoStudio, "getVideoUpload", "Get a resumable upload's progress", "Use `received_bytes` to resume after a failed or interrupted chunk.", { 200: ok("Upload", ref("VideoUpload")), 501: res("NotImplemented"), ...OWNED }, { parameters: [uploadIDParam] }),
    patch: op(T.videoStudio, "writeVideoUploadChunk", "Upload one chunk", "The raw request body (`application/octet-stream`, at most `chunk_size_bytes`) is written at `offset`. `offset` must not be past `received_bytes`; it may be earlier to re-send a chunk whose response was lost, which replaces everything from that offset onwards. A chunk that fails or stalls for 60 s is discarded in full, so resume from `received_bytes`.", {
      200: ok("Chunk stored", ref("VideoUpload")),
      408: errorResponse("No data arrived for 60 seconds; the partial chunk was discarded."),
      409: errorResponse("`offset` is past `received_bytes`, or another request is still writing this upload. Re-read the upload and resume from `received_bytes`."),
      413: errorResponse("The chunk is larger than `chunk_size_bytes` or than the remaining file size."),
      501: res("NotImplemented"),
      ...OWNED,
    }, {
      parameters: [uploadIDParam, { name: "offset", in: "query", required: true, description: "Byte offset of this chunk", schema: { type: "integer", format: "int64", minimum: 0 } }],
      requestBody: { required: true, content: { "application/octet-stream": { schema: str(undefined, { format: "binary" }) } } },
    }),
    delete: op(T.videoStudio, "cancelVideoUpload", "Cancel a resumable upload", "Deletes the upload and its partial data.", { 204: ok("Cancelled"), 501: res("NotImplemented"), ...OWNED }, { parameters: [uploadIDParam] }),
  },
  "/api/v1/video-uploads/{id}/complete": {
    post: op(T.videoStudio, "completeVideoUpload", "Finish a resumable upload and start processing", "Turns a fully received upload into a video project, exactly like `POST /api/v1/video-projects`. On 429 the upload is kept, so it can be completed once a project finishes.", {
      202: ok("Upload accepted", ref("VideoProjectCreateResponse")),
      409: errorResponse("Not every byte has been received yet, or a chunk is still being written."),
      429: res("TooManyRequests"),
      501: res("NotImplemented"),
      ...OWNED,
    }, { parameters: [uploadIDParam] }),
  },
  "/api/v1/video-projects/{id}": {
    get: op(T.videoStudio, "getVideoProject", "Get/poll a video project", "Detail responses include the full transcript and timed segments.", { 200: ok("Project", ref("VideoProject")), ...OWNED }, { parameters: [idParam("Video project ID")] }),
    patch: op(T.videoStudio, "renameVideoProject", "Rename a video project", undefined, { 200: ok("Updated project", ref("VideoProject")), ...OWNED }, { parameters: [idParam("Video project ID")], requestBody: body(ref("VideoProjectUpdateRequest")) }),
    delete: op(T.videoStudio, "deleteVideoProject", "Delete a video project and its files", undefined, { 204: ok("Deleted"), ...OWNED }, { parameters: [idParam("Video project ID")] }),
  },
  "/api/v1/video-projects/{id}/shorts/{index}/renders": {
    post: op(T.videoStudio, "renderVideoShort", "Render a short with another language's captions burned in", "Clips are rendered on first request and cached in the project; the updated project (with its `renders` list) is returned.", { 200: ok("Updated project", ref("VideoProject")), ...OWNED }, {
      parameters: [idParam("Video project ID"), { name: "index", in: "path", required: true, description: "Zero-based short index", schema: { type: "integer", minimum: 0 } }],
      requestBody: body(ref("VideoShortRenderRequest")),
    }),
  },
  "/api/v1/media/images/{id}": {
    get: op(T.media, "streamImage", "Stream image bytes", "Accepts the Authorization header (JWT or API token) or, JWT only, `?access_token=`.", {
      200: { description: "Image bytes", content: { "image/*": { schema: str(undefined, { format: "binary" }) } } },
      ...OWNED,
    }, { parameters: [idParam("Image ID")], security: [{ sessionJWT: [] }, { apiToken: [] }, { sessionJWTQuery: [] }] }),
  },
  "/api/v1/media/videos/{id}": {
    get: op(T.media, "streamVideo", "Stream video bytes", "Accepts the Authorization header (JWT or API token) or, JWT only, `?access_token=`.", {
      200: { description: "Video bytes", content: { "video/*": { schema: str(undefined, { format: "binary" }) } } },
      ...OWNED,
    }, { parameters: [idParam("Video ID")], security: [{ sessionJWT: [] }, { apiToken: [] }, { sessionJWTQuery: [] }] }),
  },
  "/api/v1/media/video-projects/{id}/{kind}": {
    get: op(T.media, "streamVideoProjectAsset", "Stream a Video Studio asset", "`kind` is one of `source`, `preview`, `subtitled`, `poster`, `contact`, `caption-srt`, `caption-vtt`, `short`, `short-poster` or `short-render`. Use `lang` for caption/render kinds, `index` for short kinds and `download=1` to force an attachment. Accepts the Authorization header (JWT or API token) or, JWT only, `?access_token=`.", {
      200: { description: "Asset bytes", content: { "application/octet-stream": { schema: str(undefined, { format: "binary" }) } } },
      ...OWNED,
    }, {
      parameters: [
        idParam("Video project ID"),
        { name: "kind", in: "path", required: true, schema: str(undefined, { enum: ["source", "preview", "subtitled", "poster", "contact", "caption-srt", "caption-vtt", "short", "short-poster", "short-render"] }) },
        { name: "lang", in: "query", schema: str(undefined, { enum: ["en", "es", "ru", "de"] }), description: "Caption/render language" },
        { name: "index", in: "query", schema: { type: "integer", minimum: 0 }, description: "Zero-based short index" },
        { name: "download", in: "query", schema: str(undefined, { enum: ["1"] }), description: "Force `Content-Disposition: attachment`" },
      ],
      security: [{ sessionJWT: [] }, { apiToken: [] }, { sessionJWTQuery: [] }],
    }),
  },
  "/api/v1/me": {
    get: op(T.account, "getMe", "Current user", undefined, { 200: ok("User", ref("Me")), ...COMMON }),
  },
  "/api/v1/me/settings": {
    put: op(T.account, "updateSettings", "Update timezone and/or language", "Shared with the Telegram bot.", { 200: ok("Updated user", ref("Me")), 400: res("BadRequest"), ...COMMON }, { requestBody: body(ref("UpdateSettingsRequest")) }),
  },
  "/api/v1/settings/options": {
    get: op(T.account, "getSettingsOptions", "Supported timezones and languages", undefined, { 200: ok("Options", ref("SettingsOptions")), ...COMMON }),
  },
  "/api/v1/usage": {
    get: op(T.account, "getUsage", "Spend by kind and period", undefined, { 200: ok("Usage", ref("Usage")), ...COMMON }),
  },
  "/api/v1/billing/checkout": {
    post: op(
      T.account,
      "createCardCheckout",
      "Start a card top-up",
      "Creates a Stripe Checkout Session for the given amount and returns the hosted payment URL. `amount_usd` must be between 5 and 100. Credit is applied only when Stripe confirms payment through the webhook.",
      {
        200: ok("Hosted checkout URL", obj({ url: str("Stripe-hosted checkout URL") })),
        400: res("BadRequest"),
        501: res("NotImplemented"),
        ...COMMON,
      },
      { requestBody: body(obj({ amount_usd: num("Amount of credit to buy, in USD", { minimum: 5, maximum: 100 }) }, ["amount_usd"])) },
    ),
  },
  "/api/v1/billing/webhook": {
    post: op(
      T.account,
      "stripeWebhook",
      "Stripe webhook",
      "Receives Stripe events. Authenticated by the `Stripe-Signature` HMAC rather than a bearer token. `checkout.session.completed` credits the buyer exactly once per session (idempotent on the session id).",
      { 200: ok("Received", obj({ received: str() })), 400: res("BadRequest"), 501: res("NotImplemented") },
      { security: [] },
    ),
  },
  "/api/v1/pricing-matrix": {
    get: op(T.account, "getPricingMatrix", "Models, markups and estimated costs", undefined, { 200: ok("Pricing", ref("PricingMatrix")), ...COMMON }),
  },
  "/api/v1/referral": {
    get: op(T.account, "getReferral", "Referral link, stats and earnings", undefined, { 200: ok("Referral", ref("Referral")), ...COMMON }),
  },
  "/api/v1/referral/redeem": {
    post: op(T.account, "redeemReferral", "Move referral earnings into credit", undefined, { 200: ok("Redeemed", ref("RedeemReferralResponse")), 400: res("BadRequest"), 501: res("NotImplemented"), ...COMMON }, {
      requestBody: body(ref("RedeemReferralRequest")),
    }),
  },
  "/api/v1/admin/users": {
    get: op(T.admin, "adminListUsers", "List/search users (admin)", undefined, { 200: ok("Users", ref("AdminUserList")), 403: res("Forbidden"), ...COMMON }, {
      parameters: [
        { name: "q", in: "query", schema: str(), description: "Username/first-name prefix, or exact user/Telegram ID" },
        { name: "page", in: "query", schema: { type: "integer", minimum: 1 } },
        { name: "page_size", in: "query", schema: { type: "integer", minimum: 1, maximum: 100 } },
      ],
    }),
  },
  "/api/v1/admin/users/{id}/credit": {
    put: op(T.admin, "adminSetCredit", "Set a user's remaining credit (admin)", undefined, { 204: ok("Updated"), 400: res("BadRequest"), 403: res("Forbidden"), 404: res("NotFound"), ...COMMON }, {
      parameters: [idParam("User ID")],
      requestBody: body(ref("SetCreditRequest")),
    }),
  },
  "/api/v1/ai/console": {
    get: op(T.ai, "aiConsoleState", "Get the server-agent conversation", "Returns the visible messages and any action awaiting approval. Available only to allow-listed accounts.", { 200: ok("Console state", ref("AIConsoleState")), 403: res("Forbidden"), ...COMMON }),
    delete: op(T.ai, "aiConsoleReset", "Start a new conversation", undefined, { 204: ok("Reset"), 403: res("Forbidden"), ...COMMON }),
  },
  "/api/v1/ai/console/messages": {
    post: op(T.ai, "aiConsoleAsk", "Send a message to the server agent", "Read-only tools run immediately. Anything that changes the server returns a `pending` action instead, which runs only after approval.", { 200: ok("Reply", ref("AIReply")), 400: res("BadRequest"), 403: res("Forbidden"), ...COMMON }, {
      requestBody: body(ref("AIAskRequest")),
    }),
  },
  "/api/v1/ai/console/actions/{id}": {
    post: op(T.ai, "aiConsoleDecide", "Approve or reject a pending action", "Approving executes the exact command shown in the pending prompt. A repeated decision is a no-op.", { 200: ok("Reply", ref("AIReply")), 400: res("BadRequest"), 403: res("Forbidden"), 404: res("NotFound"), ...COMMON }, {
      parameters: [idParam("Action ID")],
      requestBody: body(ref("AIDecisionRequest")),
    }),
  },
  "/api/v1/admin/users/{id}/role": {
    put: op(T.admin, "adminSetRole", "Promote a user to admin or demote them (admin)", "Refused when it would remove your own admin role, or when the target is the last remaining admin.", { 204: ok("Updated"), 400: res("BadRequest"), 403: res("Forbidden"), 404: res("NotFound"), 409: res("Conflict"), ...COMMON }, {
      parameters: [idParam("User ID")],
      requestBody: body(ref("SetRoleRequest")),
    }),
  },
};

const spec = {
  openapi: "3.1.0",
  info: {
    title: "Agentic SMM REST API",
    version: "1.0.0",
    summary: "AI social media manager: clients, AI post ideas, image/video generation, Instagram/TikTok/LinkedIn publishing and scheduling.",
    description:
      "Everything the Agentic SMM Telegram bot can do, over HTTP. Authenticate with `Authorization: Bearer <token>` using either a web session JWT " +
      "(from `POST /api/v1/auth/exchange`) or a long-lived personal API token (`smm_live_` + 64 hex chars, created at `POST /api/v1/settings/tokens`). " +
      "Errors are always `{ \"error\": string }`. Generation endpoints are asynchronous: they return 202 and you poll the resource until `status` is `cached` or `failed`.",
    termsOfService: "/terms",
    contact: { name: "Agentic SMM", url: "/docs" },
  },
  externalDocs: { description: "Developer documentation", url: "/docs" },
  servers: [{ url: "/", description: "Same origin as this document (the web app proxies /api/v1 to the backend)" }],
  security: [{ apiToken: [] }, { sessionJWT: [] }],
  tags: Object.values(T).map((name) => ({ name, description: TAG_DESCRIPTIONS[name] })),
  paths,
  components: {
    securitySchemes: {
      apiToken: {
        type: "http",
        scheme: "bearer",
        bearerFormat: "smm_live_<64 hex>",
        description: "Personal API token sent as `Authorization: Bearer smm_live_…`. Header-only: rejected (401) in `?access_token=`. Stored SHA-256 hashed; cannot manage tokens (403).",
      },
      sessionJWT: { type: "http", scheme: "bearer", bearerFormat: "JWT", description: "24-hour web session JWT from `POST /api/v1/auth/exchange`." },
      sessionJWTQuery: { type: "apiKey", in: "query", name: "access_token", description: "Session JWT as a query parameter, for `<img>`/`<video>` tags on media streaming endpoints only. API tokens are rejected here." },
    },
    schemas,
    responses,
  },
};

const out = join(dirname(fileURLToPath(import.meta.url)), "..", "public", "openapi.json");
writeFileSync(out, `${JSON.stringify(spec, null, 2)}\n`);
console.log(`wrote ${out} (${Object.keys(paths).length} paths)`);
