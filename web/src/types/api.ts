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
  status: "generating" | "completed" | "failed";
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
  status: "generating" | "completed" | "failed";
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
