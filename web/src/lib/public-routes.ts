const PUBLIC_PREFIXES = ["/login", "/terms", "/privacy", "/docs"];

/** Routes reachable without logging in and rendered without the app shell. */
export function isPublicRoute(pathname: string | null): boolean {
  if (!pathname) return false;
  return PUBLIC_PREFIXES.some((p) => pathname === p || pathname.startsWith(`${p}/`));
}

/** Telegram bot username (without @). Telegram usernames can't contain hyphens. */
export const BOT_USERNAME = process.env.NEXT_PUBLIC_TELEGRAM_BOT_USERNAME || "agentic_smm_bot";
export const BOT_URL = `https://t.me/${BOT_USERNAME}`;
export const CONTACT_EMAIL = process.env.NEXT_PUBLIC_CONTACT_EMAIL || "asederado@gmail.com";
export const CONTACT_TELEGRAM = process.env.NEXT_PUBLIC_CONTACT_TELEGRAM || "codingtheworldonelineatatime";
