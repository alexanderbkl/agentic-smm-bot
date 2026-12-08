import type { MetadataRoute } from "next";
import { getSiteUrl } from "@/lib/site-url";

export const dynamic = "force-dynamic";

export default function robots(): MetadataRoute.Robots {
  const base = getSiteUrl();
  return {
    rules: [
      {
        userAgent: "*",
        allow: ["/", "/docs", "/docs/", "/terms", "/privacy", "/openapi.json", "/llms.txt", "/llms-full.txt"],
        disallow: ["/app", "/login", "/admin", "/console", "/gallery", "/usage", "/credits", "/settings", "/referral", "/plan", "/images", "/videos", "/video-studio", "/create", "/history", "/impact-design-test", "/api/"],
      },
    ],
    sitemap: `${base}/sitemap.xml`,
    host: base,
  };
}
