const DEFAULT_SITE_URL = "https://agentic-smm.duckdns.org";

// Public origin used for sitemap/robots. Read at request time so the value
// from the systemd environment (WEB_UI_BASE_URL) is honoured after build.
export function getSiteUrl(): string {
  const raw = process.env.WEB_UI_BASE_URL || process.env.NEXT_PUBLIC_SITE_URL || DEFAULT_SITE_URL;
  return raw.replace(/\/+$/, "");
}
