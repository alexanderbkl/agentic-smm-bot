import type { MetadataRoute } from "next";
import { getSiteUrl } from "@/lib/site-url";

export const dynamic = "force-dynamic";

const PUBLIC_PATHS = ["/login", "/docs", "/docs/telegram", "/docs/web", "/terms", "/privacy"];

export default function sitemap(): MetadataRoute.Sitemap {
  const base = getSiteUrl();
  const lastModified = new Date();
  return PUBLIC_PATHS.map((path) => ({
    url: `${base}${path}`,
    lastModified,
    changeFrequency: path.startsWith("/docs") || path === "/login" ? "weekly" : "monthly",
    priority: path === "/login" ? 1 : 0.6,
  }));
}
