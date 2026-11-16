import { getApiBaseUrl, getStoredAuthToken } from "@/lib/api";
import type { GeneratedImage, GeneratedVideo, PostVariation } from "@/types/api";

export function getVariationText(variation: PostVariation) {
  const candidates = [variation.caption, variation.text, variation.content, variation.body, variation.copy];
  const found = candidates.find((value) => typeof value === "string" && value.trim().length > 0);
  if (found) {
    return found;
  }

  return Object.entries(variation)
    .filter(([, value]) => typeof value === "string")
    .map(([, value]) => value)
    .join("\n");
}

export function getVariationHashtags(variation: PostVariation) {
  if (Array.isArray(variation.hashtags)) {
    return variation.hashtags.filter((tag): tag is string => typeof tag === "string");
  }

  if (Array.isArray(variation.tags)) {
    return variation.tags.filter((tag): tag is string => typeof tag === "string");
  }

  if (typeof variation.tags === "string") {
    return variation.tags
      .split(/[\s,]+/)
      .map((tag) => tag.trim())
      .filter(Boolean);
  }

  return [];
}

export function buildAuthenticatedMediaUrl(
  media: Pick<GeneratedImage | GeneratedVideo, "id" | "url">,
  kind: "images" | "videos",
) {
  const token = getStoredAuthToken();
  if (!token) {
    return media.url;
  }

  const fallbackPath = `${getApiBaseUrl()}/media/${kind}/${media.id}?access_token=${encodeURIComponent(token)}`;
  if (!media.url) {
    return fallbackPath;
  }

  const absoluteUrl = media.url.startsWith("http") ? new URL(media.url) : new URL(media.url, window.location.origin);
  absoluteUrl.searchParams.set("access_token", token);
  return absoluteUrl.toString();
}

/** Platform-specific captions (omni-channel); empty strings are treated as missing. */
export function getPlatformCaptions(source: { caption_instagram?: unknown; caption_tiktok?: unknown; caption_linkedin?: unknown }) {
  const clean = (value: unknown) => (typeof value === "string" && value.trim().length > 0 ? value : undefined);
  return { instagram: clean(source.caption_instagram), tiktok: clean(source.caption_tiktok), linkedin: clean(source.caption_linkedin) };
}

/** Authenticated URL for Video Studio media (video/shorts/captions). */
export function buildVideoProjectMediaUrl(url: string | undefined, options?: { download?: boolean }) {
  if (!url) {
    return "";
  }
  const token = getStoredAuthToken();
  const absolute = new URL(url, typeof window === "undefined" ? "http://localhost" : window.location.origin);
  if (token) {
    absolute.searchParams.set("access_token", token);
  }
  if (options?.download) {
    absolute.searchParams.set("download", "1");
  }
  return typeof window === "undefined" ? `${absolute.pathname}${absolute.search}` : absolute.toString();
}
