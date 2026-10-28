import type { MetadataRoute } from "next";
import { source } from "@/lib/docs-source";
import { getSiteUrl } from "@/lib/site-url";

export const dynamic = "force-dynamic";

const LEGAL_PATHS = ["/terms", "/privacy"];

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
    { url: `${base}/login`, lastModified, changeFrequency: "weekly", priority: 1 },
    ...docs,
    ...LEGAL_PATHS.map((path) => ({
      url: `${base}${path}`,
      lastModified,
      changeFrequency: "monthly" as const,
      priority: 0.4,
    })),
  ];
}
