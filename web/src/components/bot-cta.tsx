"use client";

import { useEffect, useState } from "react";
import { BOT_URL, BOT_USERNAME } from "@/lib/public-routes";
import { trackEvent } from "@/lib/analytics";

/**
 * Telegram deep link used by every marketing CTA.
 *
 * A cold visitor cannot use the web login widget — it only works for Telegram
 * accounts that already pressed Start in the bot. So the primary call to action
 * must open the bot directly, and the bot creates the account (plus the $1
 * signup credit) on first contact.
 *
 * The optional `utm_source` on the landing URL is forwarded as the Telegram
 * /start payload (`lp_<source>`), which the bot logs. That is the only way to
 * attribute a signup to a channel across the Telegram boundary.
 */
function sanitize(value: string | null): string {
  if (!value) return "";
  return value
    .toLowerCase()
    .replace(/[^a-z0-9_-]/g, "")
    .slice(0, 32);
}

export function useBotDeepLink() {
  const [source, setSource] = useState("");

  useEffect(() => {
    try {
      const params = new URLSearchParams(window.location.search);
      setSource(sanitize(params.get("utm_source")));
    } catch {
      // URLSearchParams is always available; be defensive anyway.
    }
  }, []);

  const payload = source ? `lp_${source}` : "lp_site";
  return { href: `${BOT_URL}?start=${payload}`, source: source || "site" };
}

type Props = {
  children: React.ReactNode;
  className?: string;
  /** Distinguishes hero / pricing / final CTA in analytics. */
  placement: string;
};

export function BotCta({ children, className, placement }: Props) {
  const { href, source } = useBotDeepLink();

  return (
    <a
      className={className}
      href={href}
      rel="noopener noreferrer"
      target="_blank"
      onClick={() => trackEvent("cta_click", { channel: source, placement, destination: "telegram_bot" })}
    >
      {children}
    </a>
  );
}

export { BOT_USERNAME };
