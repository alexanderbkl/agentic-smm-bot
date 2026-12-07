"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { CreditCard, ExternalLink, RefreshCw, Send, Star } from "lucide-react";
import { useT } from "@/contexts/i18n-context";
import { telegramBotLinks, useIntegrations } from "@/hooks/use-integrations";
import { useMe } from "@/hooks/use-me";
import { apiFetch } from "@/lib/api";
import { rememberPendingCheckout, takePendingCheckout, trackEvent } from "@/lib/analytics";
import {
  BUY_CREDITS_START_PAYLOAD,
  FRAGMENT_STARS_URL,
  MAX_TOP_UP_USD,
  MIN_TOP_UP_USD,
  TOP_UP_PRESETS_USD,
  starsForUsd,
} from "@/lib/credits";

export default function CreditsPage() {
  const t = useT();
  const { me, refresh } = useMe();
  const { botUsername } = useIntegrations();
  const links = telegramBotLinks(botUsername, BUY_CREDITS_START_PAYLOAD);
  const [paying, setPaying] = useState<number | null>(null);
  const [payError, setPayError] = useState<string | null>(null);

  const payByCard = async (usd: number) => {
    setPaying(usd);
    setPayError(null);
    rememberPendingCheckout(usd);
    trackEvent("begin_checkout", { currency: "USD", value: usd, method: "card" });
    try {
      const { url } = await apiFetch<{ url: string }>("/billing/checkout", {
        method: "POST",
        body: JSON.stringify({ amount_usd: usd }),
      });
      window.location.assign(url);
    } catch {
      setPayError(t("credits.cardError"));
      setPaying(null);
    }
  };

  // Coming back from Telegram after paying: show the new balance.
  useEffect(() => {
    const onVisible = () => {
      if (document.visibilityState === "visible") {
        void refresh();
      }
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => document.removeEventListener("visibilitychange", onVisible);
  }, [refresh]);

  // Coming back from Stripe: the webhook has already credited the balance.
  // Report the conversion once and drop the query string so a reload does
  // not count it twice.
  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    if (params.get("checkout") !== "success") {
      return;
    }
    const usd = takePendingCheckout();
    trackEvent("purchase", { currency: "USD", ...(usd !== null ? { value: usd } : {}) });
    void refresh();
    window.history.replaceState({}, "", "/credits");
  }, [refresh]);

  const steps = [
    t("credits.step1", { bot: `@${botUsername}` }),
    t("credits.step2", { min: MIN_TOP_UP_USD, max: MAX_TOP_UP_USD }),
    t("credits.step3"),
    t("credits.step4"),
  ];

  return (
    <div className="mx-auto max-w-3xl space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h2 className="text-xl font-semibold sm:text-2xl">{t("credits.title")}</h2>
          <p className="mt-1 text-sm text-foreground/70">{t("credits.subtitle")}</p>
        </div>
        <div className="flex items-center gap-2 rounded-[var(--radius)] border border-border bg-sidebar px-4 py-2 text-sm">
          <span>
            {t("usage.remaining")} <span className="font-semibold">{me ? `$${me.credit_balance_usd.toFixed(2)}` : "…"}</span>
          </span>
          <button
            aria-label={t("credits.refreshBalance")}
            className="inline-flex h-8 w-8 items-center justify-center rounded-[var(--radius-control)] text-foreground/70 hover:bg-background hover:text-foreground"
            onClick={() => void refresh()}
            title={t("credits.refreshBalance")}
            type="button"
          >
            <RefreshCw className="h-4 w-4" />
          </button>
        </div>
      </div>

      <section className="rounded-[var(--radius)] border border-border bg-sidebar p-4 sm:p-6">
        <h3 className="text-base font-semibold">{t("credits.howTitle")}</h3>
        <ul className="mt-3 list-disc space-y-2 pl-5 text-sm text-foreground/80">
          <li>{t("credits.how1")}</li>
          <li>{t("credits.how2")}</li>
          <li>
            {t("credits.how3")}{" "}
            <Link className="text-[var(--accent)] underline-offset-2 hover:underline" href="/usage">{t("nav.usage")}</Link>
          </li>
          <li>
            {t("credits.how4")}{" "}
            <Link className="text-[var(--accent)] underline-offset-2 hover:underline" href="/referral">{t("nav.referrals")}</Link>
          </li>
        </ul>
      </section>

      <section className="rounded-[var(--radius)] border border-border bg-sidebar p-4 sm:p-6">
        <h3 className="flex items-center gap-2 text-base font-semibold">
          <CreditCard aria-hidden="true" className="h-4 w-4 text-[var(--accent)]" />
          {t("credits.cardTitle")}
        </h3>
        <p className="mt-2 text-sm text-foreground/80">{t("credits.cardIntro")}</p>
        <div className="mt-4 grid gap-2 sm:grid-cols-2">
          {TOP_UP_PRESETS_USD.map((usd) => (
            <button
              key={usd}
              className="inline-flex min-h-11 items-center justify-center rounded-[var(--radius-control)] bg-[var(--accent)] px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
              disabled={paying !== null}
              onClick={() => void payByCard(usd)}
              type="button"
            >
              {paying === usd ? t("common.loading") : t("credits.cardPay", { usd })}
            </button>
          ))}
        </div>
        {payError ? <p className="mt-3 text-sm text-red-500">{payError}</p> : null}
        <p className="mt-3 text-xs text-foreground/70">{t("credits.cardNote")}</p>
      </section>

      <section className="rounded-[var(--radius)] border border-border bg-sidebar p-4 sm:p-6">
        <h3 className="flex items-center gap-2 text-base font-semibold">
          <Star aria-hidden="true" className="h-4 w-4 text-[var(--accent)]" />
          {t("credits.starsTitle")}
        </h3>
        <p className="mt-2 text-sm text-foreground/80">{t("credits.starsIntro", { stars: starsForUsd(10) })}</p>
        <ul className="mt-4 grid gap-2 sm:grid-cols-2">
          {TOP_UP_PRESETS_USD.map((usd) => (
            <li key={usd} className="rounded-[var(--radius-control)] border border-border bg-background px-3 py-2 text-sm">
              <span className="font-semibold">${usd}</span>
              <span className="text-foreground/70"> · {t("credits.starsAmount", { stars: starsForUsd(usd) })}</span>
            </li>
          ))}
        </ul>
        <ol className="mt-5 list-decimal space-y-2 pl-5 text-sm text-foreground/80">
          {steps.map((step) => (
            <li key={step}>{step}</li>
          ))}
        </ol>

        <div className="mt-6 flex flex-col gap-2 sm:flex-row sm:items-center">
          <a
            className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)]"
            href={links.app}
            onClick={() => trackEvent("begin_checkout", { method: "telegram_stars" })}
          >
            <Send aria-hidden="true" className="h-4 w-4" />
            {t("credits.openTelegram")}
          </a>
          <a
            className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] border border-border px-4 py-2 text-sm text-foreground transition-colors hover:bg-background"
            href={links.web}
            rel="noopener noreferrer"
            target="_blank"
          >
            <ExternalLink aria-hidden="true" className="h-4 w-4" />
            {t("credits.openTelegramWeb")}
          </a>
        </div>
        <p className="mt-4 text-xs text-foreground/70">
          {t("credits.fragmentHint")}{" "}
          <a className="text-[var(--accent)] underline-offset-2 hover:underline" href={FRAGMENT_STARS_URL} rel="noopener noreferrer" target="_blank">
            fragment.com/stars
          </a>
        </p>
      </section>
    </div>
  );
}
