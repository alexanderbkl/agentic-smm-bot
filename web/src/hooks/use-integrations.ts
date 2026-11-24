"use client";

import { useEffect, useState } from "react";
import { apiFetch } from "@/lib/api";
import { BOT_USERNAME, CONTACT_EMAIL, CONTACT_TELEGRAM } from "@/lib/public-routes";
import type { IntegrationsResponse } from "@/types/api";

export type Integrations = {
  contactEmail: string;
  contactTelegram: string;
  /** null until the backend has answered. */
  tiktokOAuthEnabled: boolean | null;
  /** True while TikTok reviews the app: connecting would fail, so show the notice. */
  tiktokConnectPaused: boolean | null;
  linkedinOAuthEnabled: boolean | null;
  botUsername: string;
};

const FALLBACK: Integrations = {
  contactEmail: CONTACT_EMAIL,
  contactTelegram: CONTACT_TELEGRAM,
  tiktokOAuthEnabled: null,
  tiktokConnectPaused: null,
  linkedinOAuthEnabled: null,
  botUsername: BOT_USERNAME,
};

let cached: Promise<IntegrationsResponse> | null = null;

function toIntegrations(response: IntegrationsResponse): Integrations {
  return {
    contactEmail: response.contact_email || FALLBACK.contactEmail,
    contactTelegram: (response.contact_telegram || FALLBACK.contactTelegram).replace(/^@/, ""),
    tiktokOAuthEnabled: Boolean(response.tiktok_oauth_enabled),
    tiktokConnectPaused: Boolean(response.tiktok_connect_paused),
    linkedinOAuthEnabled: Boolean(response.linkedin_oauth_enabled),
    // NEXT_PUBLIC_TELEGRAM_BOT_USERNAME wins when set; otherwise use the bot the backend is connected to.
    botUsername: process.env.NEXT_PUBLIC_TELEGRAM_BOT_USERNAME || response.bot_username || FALLBACK.botUsername,
  };
}

/** Server-provided contact details and integration flags (GET /integrations), with env/doc fallbacks. */
export function useIntegrations() {
  const [integrations, setIntegrations] = useState<Integrations>(FALLBACK);

  useEffect(() => {
    let active = true;
    cached ??= apiFetch<IntegrationsResponse>("/integrations");
    cached
      .then((response) => {
        if (active && response) {
          setIntegrations(toIntegrations(response));
        }
      })
      .catch(() => {
        cached = null;
      });
    return () => {
      active = false;
    };
  }, []);

  return integrations;
}

export function telegramBotLinks(botUsername: string, start: string) {
  const domain = encodeURIComponent(botUsername);
  const payload = encodeURIComponent(start);
  return {
    app: `tg://resolve?domain=${domain}&start=${payload}`,
    web: `https://t.me/${domain}?start=${payload}`,
  };
}
