export type JwtPayload = {
  user_id?: string | number;
  telegram_id?: string | number;
  exp?: number;
  [key: string]: unknown;
};

export type AuthExchangeResponse = {
  access_token: string;
  expires_at: string;
};

export type ApiErrorResponse = {
  error?: string;
  [key: string]: unknown;
};

export type Client = {
  id: number;
  name: string;
  material: string;
  goals: string;
  platform: string;
  language: string;
  created_at: string;
  instagram_connected?: boolean;
  tiktok_connected?: boolean;
  tiktok_token_expires_at?: string;
  tiktok_refresh_token_expires_at?: string;
  linkedin_connected?: boolean;
  linkedin_token_expires_at?: string;
  [key: string]: unknown;
};

export type ClientListResponse = {
  clients: Client[];
};

export type ClientPayload = Pick<
  Client,
  "name" | "material" | "goals" | "platform" | "language"
>;

export type InstagramConnectPayload = {
  account_id: string;
  access_token: string;
};

export type TikTokAuthorizeResponse = {
  url: string;
};

export type LinkedInAuthorizeResponse = {
  url: string;
};

export type IntegrationsResponse = {
  contact_email: string;
  contact_telegram: string;
  tiktok_oauth_enabled: boolean;
  tiktok_connect_paused?: boolean;
  linkedin_oauth_enabled?: boolean;
  bot_username: string;
};

export type PostVariation = {
  caption?: string;
  caption_instagram?: string;
  caption_tiktok?: string;
  caption_linkedin?: string;
  image_prompt?: string;
  hashtags?: string[];
  text?: string;
  content?: string;
  body?: string;
  copy?: string;
  tags?: string[] | string;
  [key: string]: unknown;
};

export type PostIdeasResponse = {
  session_id?: number;
  variations?: PostVariation[];
  [key: string]: unknown;
};

export type PostDraft = {
  id: number;
  client_id: number;
  variation_index?: number;
  caption: string;
  caption_instagram?: string;
  caption_tiktok?: string;
  caption_linkedin?: string;
  hashtags: string[];
  image_prompt?: string;
  cost_usd?: number;
  status: string;
  scheduled_at?: string | null;
  created_at: string;
  images?: GeneratedImage[];
  videos?: GeneratedVideo[];
  [key: string]: unknown;
};

export type PostsResponse = {
  posts: PostDraft[];
};

export type GeneratedImage = {
  id: number;
  status: "generating" | "cached" | "saved" | "failed" | "discarded";
  url: string | null;
  created_at: string;
  client_id?: number;
  post_draft_id?: number;
  provider?: string;
  cost_usd?: number;
  prompt?: string;
  /** Wizard variation (0-2), or -1 for standalone/detached media. */
  variation_index?: number;
  [key: string]: unknown;
};

export type ImagesResponse = {
  images: GeneratedImage[];
};

export type GeneratedVideo = {
  id: number;
  status: "generating" | "cached" | "saved" | "failed" | "discarded";
  url: string | null;
  created_at: string;
  client_id?: number;
  post_draft_id?: number;
  image_id?: number;
  provider?: string;
  cost_usd?: number;
  prompt?: string;
  /** Wizard variation (0-2), or -1 for standalone/detached media. */
  variation_index?: number;
  [key: string]: unknown;
};

export type VideosResponse = {
  videos: GeneratedVideo[];
};

export type MeResponse = {
  id: number;
  telegram_id: number;
  username?: string;
  first_name?: string;
  is_admin: boolean;
  /** Whether this account may use the AI console (separate from admin). */
  ai_console?: boolean;
  credit_balance_usd: number;
  timezone?: string;
  preferred_language?: string;
};

export type SettingsOptions = {
  timezones: { id: string; label: string }[];
  languages: { code: string; name: string }[];
};

export type RoastResponse = {
  critique: string;
  cost_usd?: number;
  session_id?: number;
};

export type BulkPlanStartResponse = {
  job_id: string;
  status: "running";
  total: number;
};

export type BulkPlanItem = {
  post_draft_id: number;
  caption: string;
  scheduled_at?: string;
  image_id?: number;
  video_id?: number;
  error?: string;
};

export type BulkPlanJob = {
  job_id: string;
  client_id: number;
  status: "running" | "completed" | "failed";
  total: number;
  completed: number;
  failed: number;
  error?: string;
  items?: BulkPlanItem[];
  created_at?: string;
  updated_at?: string;
};

export type UsageKind = {
  kind: "text" | "image" | "video";
  count: number;
  cost_usd: number;
};

export type UsagePeriod = {
  total_usd: number;
  by_kind: UsageKind[];
};

export type UsageResponse = {
  total_usd: number;
  by_kind: UsageKind[];
  periods: Record<"day" | "week" | "month" | "total", UsagePeriod>;
};

export type AdminUser = {
  id: number;
  telegram_id: number;
  username?: string;
  first_name?: string;
  role: "user" | "admin";
  credit_balance_usd: number;
  spent_usd: number;
};

export type AdminUsersResponse = {
  users: AdminUser[];
  total: number;
  page: number;
  page_size: number;
};

export type ModelPrice = {
  provider: string;
  label: string;
  markup_percent: number;
  estimated_cost_usd: number;
};

export type VideoModelPrice = ModelPrice & {
  price_per_second_usd: number;
  per_input_image_usd: number;
  min_duration_seconds: number;
  max_duration_seconds: number;
  duration_step_seconds: number;
};

export type PricingMatrix = {
  text: ModelPrice[];
  image: ModelPrice[];
  video: VideoModelPrice[];
};

export type ReferralModel = {
  provider: string;
  kind: string;
  label: string;
  markup_percent: number;
  referrer_percent: number;
  earned_usd: number;
};

export type ReferralOverview = {
  code: string;
  link: string;
  referred_count: number;
  total_earned_usd: number;
  share_percent: number;
  signup_bonus_usd: number;
  referred_bonus_usd: number;
  models: ReferralModel[];
  withdrawals_enabled: boolean;
  available_usd: number;
  reserved_usd: number;
  min_redeem_usd: number;
};

export type ApiToken = {
  id: number;
  name: string;
  prefix: string;
  expires_at?: string | null;
  last_used_at?: string | null;
  created_at: string;
};

export type ApiTokenList = {
  tokens: ApiToken[];
};

/** Returned only by POST /settings/tokens; `raw_token` is never shown again. */
export type CreatedApiToken = ApiToken & {
  raw_token: string;
};

export type ContentSessionKind = "post_ideas" | "newsjack" | "roast" | "bulk_plan" | "standalone_media";

export type ContentSessionMetadata = {
  // roast sessions
  critique?: string;
  draft_text?: string;
  image_data_url?: string;
  image_attached?: boolean;
  image_bytes?: number;
  cost_usd?: number;
  // post_modify history (newest last, max 20)
  alternates?: PostVariation[];
  [key: string]: unknown;
};

export type ContentSession = {
  id: number;
  client_id: number;
  kind: ContentSessionKind;
  topic: string;
  instructions: string;
  language: string;
  status: "active" | "completed";
  variations: PostVariation[];
  metadata: ContentSessionMetadata;
  created_at: string;
  updated_at: string;
};

export type ContentSessionsResponse = {
  sessions: ContentSession[];
  total: number;
  limit: number;
  offset: number;
};

export type ContentPlanMediaKind = "text" | "image" | "video";

export type ContentPlanSlot = {
  index: number;
  scheduled_at: string;
  kind: ContentPlanMediaKind;
  generated: boolean;
  keep: boolean;
  caption: string;
  caption_instagram?: string;
  caption_tiktok?: string;
  caption_linkedin?: string;
  hashtags: string[];
  image_prompt?: string;
  cost_usd?: number;
  post_draft_id?: number;
  image_id?: number;
  video_id?: number;
  error?: string;
  media_ready: boolean;
  uploaded_media: boolean;
  uploaded_image: boolean;
  uploaded_video: boolean;
};

export type ContentPlan = {
  id: string;
  client_id: number;
  client_name?: string;
  days: number;
  posts_per_day: number;
  kind: ContentPlanMediaKind;
  theme?: string;
  master_plan?: string;
  language: string;
  model?: string;
  status: "draft" | "saving" | "saved";
  busy: boolean;
  slots: ContentPlanSlot[];
  saved: number;
  failed: number;
  created_at: string;
  updated_at: string;
};

export type ContentPlansResponse = {
  plans: ContentPlan[];
};

export type ContentPlanSaveResponse = {
  plan: ContentPlan;
  saved: number;
  failed: number;
};

// --- Video Studio ---------------------------------------------------------

export type VideoProjectStatus = "uploaded" | "queued" | "processing" | "ready" | "failed";

export type VideoProjectSegment = {
  start: number;
  end: number;
  text: string;
};

export type VideoProjectCaption = {
  language: string;
  label: string;
  srt_url: string;
  vtt_url: string;
  is_source: boolean;
};

export type VideoProjectShortRender = {
  language: string;
  label: string;
  url: string;
};

export type VideoProjectShort = {
  index: number;
  start: number;
  end: number;
  duration: number;
  title: string;
  hook: string;
  reason: string;
  score: number;
  /** Title burned into the first seconds of the short. */
  overlay_title?: string;
  /** Overlay title per caption language, used by language renders. */
  overlay_titles?: Record<string, string>;
  video_url?: string;
  poster_url?: string;
  renders: VideoProjectShortRender[];
};

export type VideoShortsLength = "auto" | "under_30s" | "30s_1m" | "1m_2m" | "2m_3m";

/** Shorts length range and count; count 0 means automatic. */
export type VideoShortsOptions = {
  length: VideoShortsLength;
  count: number;
};

export type VideoProjectAnalysis = {
  title: string;
  summary: string;
  hook: string;
  tags: string[];
  topics: string[];
  language: string;
};

export type VideoProjectAssets = {
  poster_url?: string;
  contact_sheet_url?: string;
  preview_url?: string;
  preview_seconds?: number;
  subtitled_url?: string;
  source_url?: string;
};

export type VideoProject = {
  id: number;
  client_id?: number;
  title: string;
  status: VideoProjectStatus;
  progress: number;
  /** Human-readable pipeline stage, e.g. "Transcribing the audio". */
  stage?: string;
  source_filename: string;
  source_size_bytes: number;
  duration_seconds: number;
  width: number;
  height: number;
  language: string;
  error_message?: string;
  /** What processing this video cost, billed when the upload was accepted. */
  charged_usd: number;
  /** True when a failed run refunded the charge. */
  refunded: boolean;
  created_at: string;
  updated_at: string;
  transcript?: string;
  segments?: VideoProjectSegment[];
  captions: VideoProjectCaption[];
  analysis: VideoProjectAnalysis;
  /** Missing on responses from an older backend. */
  shorts_options?: VideoShortsOptions;
  shorts: VideoProjectShort[];
  assets: VideoProjectAssets;
  translation_errors?: Record<string, string>;
};

export type VideoProjectListResponse = {
  projects: VideoProject[];
  total: number;
  /** Current per-minute rate, so the panel can estimate before an upload. */
  price_per_minute_usd?: number;
};

export type VideoProjectCreateResponse = {
  project: VideoProject;
};

export type VideoUpload = {
  id: string;
  client_id: number | null;
  filename: string;
  size_bytes: number;
  received_bytes: number;
  chunk_size_bytes: number;
  created_at: string;
  updated_at: string;
  complete: boolean;
  progress: number;
  shorts_options?: VideoShortsOptions;
};

export type AIMessage = {
  id: number;
  role: "user" | "assistant";
  content: string;
  tool_name?: string;
  created_at?: string;
};

export type AIPendingAction = {
  id: number;
  tool?: string;
  prompt: string;
};

export type AIConsoleState = {
  model: string;
  messages: AIMessage[];
  pending?: AIPendingAction;
};

export type AIReply = {
  text: string;
  pending?: AIPendingAction;
};
