import type { MetadataRoute } from "next";
import { source } from "@/lib/docs-source";
import { getSiteUrl } from "@/lib/site-url";

export const dynamic = "force-dynamic";

const LEGAL_PATHS = ["/terms", "/privacy"];

/** Feature landing pages that target a single long-tail query each. */
const FEATURE_PATHS = ["/video-to-shorts", "/image-to-video", "/roast-my-post"];

export default function sitemap(): MetadataRoute.Sitemap {
  const base = getSiteUrl();
  const lastModified = new Date();
  const docs: MetadataRoute.Sitemap = source.getPages().map((page) => ({
    url: `${base}${page.url}`,
    lastModified,
    changeFrequency: "weekly",
    priority: page.url === "/docs" ? 0.9 : 0.7,
  }));
  return [
    { url: `${base}/`, lastModified, changeFrequency: "daily", priority: 1 },
    ...FEATURE_PATHS.map((path) => ({
      url: `${base}${path}`,
      lastModified,
      changeFrequency: "monthly" as const,
      priority: 0.8,
    })),
    ...docs,
    ...LEGAL_PATHS.map((path) => ({
      url: `${base}${path}`,
      lastModified,
      changeFrequency: "monthly" as const,
      priority: 0.4,
    })),
  ];
}
