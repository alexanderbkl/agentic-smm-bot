"use client";

import { useCallback, useEffect, useState } from "react";
import { Check, Copy, LoaderCircle, Share2 } from "lucide-react";
import { useT } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { notifyMeChanged } from "@/hooks/use-me";
import { apiFetch, ApiError } from "@/lib/api";
import type { ReferralOverview } from "@/types/api";

function usd(value: number) {
  return `$${value.toFixed(4)}`;
}

export default function ReferralPage() {
  const { notify } = useToast();
  const t = useT();
  const [data, setData] = useState<ReferralOverview | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const [isRedeeming, setIsRedeeming] = useState(false);

  const load = useCallback(async () => {
    try {
      setData(await apiFetch<ReferralOverview>("/referral"));
      setError(null);
    } catch (caught) {
      setError(caught instanceof ApiError ? caught.message : t("referral.loadFailed"));
    }
  }, [t]);

  useEffect(() => {
     
    void load();
  }, [load]);

  const copyLink = async () => {
    if (!data?.link) {
      return;
    }
    try {
      await navigator.clipboard.writeText(data.link);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    } catch {
      notify(t("referral.copyFailed"), "error");
    }
  };

  const shareLink = async () => {
    if (!data?.link) {
      return;
    }
    const text = t("referral.shareText");
    if (navigator.share) {
      try {
        await navigator.share({ title: "Agentic SMM", text, url: data.link });
        return;
      } catch {
        return;
      }
    }
    window.open(`https://t.me/share/url?url=${encodeURIComponent(data.link)}&text=${encodeURIComponent(text)}`, "_blank", "noopener,noreferrer");
  };

  const redeem = async () => {
    setIsRedeeming(true);
    try {
      const response = await apiFetch<{ redeemed_usd: number }>("/referral/redeem", {
        method: "POST",
        body: JSON.stringify({ amount_usd: 0 }),
      });
      notify(t("referral.redeemed", { amount: usd(response.redeemed_usd) }), "success");
      notifyMeChanged();
      await load();
    } catch (caught) {
      notify(caught instanceof ApiError ? caught.message : t("referral.redeemFailed"), "error");
    } finally {
      setIsRedeeming(false);
    }
  };

  if (error) {
    return <p className="text-sm text-[var(--destructive)]">{error}</p>;
  }
  if (!data) {
    return (
      <p className="flex items-center gap-2 text-sm text-foreground/60">
        <LoaderCircle className="h-4 w-4 animate-spin" /> {t("common.loading")}
      </p>
    );
  }

  const canRedeem = data.available_usd > 0 && data.available_usd >= data.min_redeem_usd;

  return (
    <div className="mx-auto w-full max-w-3xl space-y-4 sm:space-y-6">
      <div>
        <h2 className="text-xl font-semibold sm:text-2xl">{t("referral.title")}</h2>
        <p className="mt-1 text-sm text-foreground/65">
          {t("referral.intro", { percent: data.share_percent })}
          {data.signup_bonus_usd > 0 ? ` ${t("referral.signupBonus", { amount: usd(data.signup_bonus_usd) })}` : ""}
          {data.referred_bonus_usd > 0 ? ` ${t("referral.referredBonus", { amount: usd(data.referred_bonus_usd) })}` : ""}
        </p>
      </div>

      <section className="rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
        <p className="text-xs uppercase tracking-wide text-foreground/60">{t("referral.yourLink")}</p>
        {data.link ? (
          <>
            <p className="mt-2 break-all rounded-[var(--radius-control)] border border-border bg-background px-3 py-2 text-sm">{data.link}</p>
            <div className="mt-3 grid gap-2 sm:grid-cols-2">
              <button
                className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] border border-border px-3 text-sm transition-colors hover:bg-background"
                onClick={() => void copyLink()}
                type="button"
              >
                {copied ? <Check className="h-4 w-4 text-[var(--accent)]" /> : <Copy className="h-4 w-4" />}
                {copied ? t("referral.copied") : t("referral.copy")}
              </button>
              <button
                className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)]"
                onClick={() => void shareLink()}
                type="button"
              >
                <Share2 className="h-4 w-4" /> {t("referral.share")}
              </button>
            </div>
          </>
        ) : (
          <p className="mt-2 text-sm text-foreground/70">
            {t("referral.linkUnavailable")} <span className="font-mono">{data.code}</span>
          </p>
        )}
      </section>

      <div className="grid gap-3 sm:grid-cols-3">
        {[
          [t("referral.referredUsers"), String(data.referred_count)],
          [t("referral.totalEarned"), usd(data.total_earned_usd)],
          [t("referral.available"), usd(data.available_usd)],
        ].map(([label, value]) => (
          <div key={label} className="rounded-[var(--radius)] border border-border bg-sidebar p-4">
            <p className="text-xs uppercase tracking-wide text-foreground/60">{label}</p>
            <p className="mt-2 text-xl font-semibold">{value}</p>
          </div>
        ))}
      </div>

      <section className="rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
        <h3 className="text-sm font-medium">{t("referral.balance")}</h3>
        <p className="mt-1 text-sm text-foreground/65">
          {t("referral.availableAmount", { amount: usd(data.available_usd) })}
          {data.reserved_usd > 0 ? ` · ${t("referral.reserved", { amount: usd(data.reserved_usd) })}` : ""}
        </p>
        <button
          className="mt-3 inline-flex min-h-11 w-full items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-4 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-50 sm:w-auto"
          disabled={!canRedeem || isRedeeming}
          onClick={() => void redeem()}
          type="button"
        >
          {isRedeeming ? <LoaderCircle className="h-4 w-4 animate-spin" /> : null}
          {t("referral.redeem")}
        </button>
        {!canRedeem && data.min_redeem_usd > 0 ? (
          <p className="mt-2 text-xs text-foreground/60">{t("referral.minRedeem", { amount: usd(data.min_redeem_usd) })}</p>
        ) : null}
        {data.withdrawals_enabled ? (
          <p className="mt-2 text-xs text-foreground/60">{t("referral.withdrawals")}</p>
        ) : null}
      </section>

      {data.models.length > 0 ? (
        <section className="overflow-x-auto rounded-[var(--radius)] border border-border">
          <table className="w-full min-w-[28rem] text-left text-sm">
            <thead className="bg-sidebar text-xs uppercase text-foreground/60">
              <tr>
                <th className="px-3 py-2">{t("referral.model")}</th>
                <th className="px-3 py-2">{t("referral.markup")}</th>
                <th className="px-3 py-2">{t("referral.yourShare")}</th>
                <th className="px-3 py-2">{t("referral.earned")}</th>
              </tr>
            </thead>
            <tbody>
              {data.models.map((model) => (
                <tr key={`${model.kind}-${model.provider}`} className="border-t border-border">
                  <td className="px-3 py-2">{model.label}</td>
                  <td className="px-3 py-2">{model.markup_percent}%</td>
                  <td className="px-3 py-2">{model.referrer_percent}%</td>
                  <td className="px-3 py-2">{usd(model.earned_usd)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      ) : null}
    </div>
  );
}
