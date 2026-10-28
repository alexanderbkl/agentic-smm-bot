import type { MetadataRoute } from "next";
import { getSiteUrl } from "@/lib/site-url";

export const dynamic = "force-dynamic";

export default function robots(): MetadataRoute.Robots {
  const base = getSiteUrl();
  return {
    rules: [
      {
        userAgent: "*",
        allow: ["/login", "/docs", "/docs/", "/terms", "/privacy", "/openapi.json", "/llms.txt", "/llms-full.txt"],
        disallow: ["/admin", "/gallery", "/usage", "/credits", "/settings", "/referral", "/api/"],
      },
    ],
    sitemap: `${base}/sitemap.xml`,
    host: base,
  };
}
