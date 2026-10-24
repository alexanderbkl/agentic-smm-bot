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
  [key: string]: unknown;
};

export type ClientListResponse = {
  clients: Client[];
};

export type ClientPayload = Pick<
  Client,
  "name" | "material" | "goals" | "platform" | "language"
>;

export type PostVariation = {
  caption?: string;
  hashtags?: string[];
  text?: string;
  content?: string;
  body?: string;
  copy?: string;
  tags?: string[] | string;
  [key: string]: unknown;
};

export type PostIdeasResponse = {
  variations?: PostVariation[];
  [key: string]: unknown;
};

export type PostDraft = {
  id: number;
  client_id: number;
  caption: string;
  hashtags: string[];
  status: string;
  created_at: string;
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
  credit_balance_usd: number;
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
