"use client";

import { useCallback, useEffect, useState } from "react";
import { Check, Copy, LoaderCircle, Share2 } from "lucide-react";
import { useToast } from "@/contexts/toast-context";
import { notifyMeChanged } from "@/hooks/use-me";
import { apiFetch, ApiError } from "@/lib/api";
import type { ReferralOverview } from "@/types/api";

function usd(value: number) {
  return `$${value.toFixed(4)}`;
}

export default function ReferralPage() {
  const { notify } = useToast();
  const [data, setData] = useState<ReferralOverview | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const [isRedeeming, setIsRedeeming] = useState(false);

  const load = useCallback(async () => {
    try {
      setData(await apiFetch<ReferralOverview>("/referral"));
      setError(null);
    } catch (caught) {
      setError(caught instanceof ApiError ? caught.message : "Failed to load referral data.");
    }
  }, []);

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
      notify("Could not copy the link.", "error");
    }
  };

  const shareLink = async () => {
    if (!data?.link) {
      return;
    }
    const text = "Create social media content with AI:";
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
      notify(`Redeemed ${usd(response.redeemed_usd)} to your credit balance.`, "success");
      notifyMeChanged();
      await load();
    } catch (caught) {
      notify(caught instanceof ApiError ? caught.message : "Failed to redeem.", "error");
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
        <LoaderCircle className="h-4 w-4 animate-spin" /> Loading…
      </p>
    );
  }

  const canRedeem = data.available_usd > 0 && data.available_usd >= data.min_redeem_usd;

  return (
    <div className="mx-auto w-full max-w-3xl space-y-4 sm:space-y-6">
      <div>
        <h2 className="text-xl font-semibold sm:text-2xl">Referrals</h2>
        <p className="mt-1 text-sm text-foreground/65">
          Invite friends and earn {data.share_percent}% of the markup on their generations.
          {data.signup_bonus_usd > 0 ? ` You get ${usd(data.signup_bonus_usd)} when someone signs up` : ""}
          {data.referred_bonus_usd > 0 ? `${data.signup_bonus_usd > 0 ? ", and they get" : " They get"} ${usd(data.referred_bonus_usd)}.` : data.signup_bonus_usd > 0 ? "." : ""}
        </p>
      </div>

      <section className="rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
        <p className="text-xs uppercase tracking-wide text-foreground/60">Your referral link</p>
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
                {copied ? "Copied" : "Copy link"}
              </button>
              <button
                className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)]"
                onClick={() => void shareLink()}
                type="button"
              >
                <Share2 className="h-4 w-4" /> Share
              </button>
            </div>
          </>
        ) : (
          <p className="mt-2 text-sm text-foreground/70">
            The bot link is unavailable right now. Your referral code is <span className="font-mono">{data.code}</span>.
          </p>
        )}
      </section>

      <div className="grid gap-3 sm:grid-cols-3">
        {[
          ["Referred users", String(data.referred_count)],
          ["Total earned", usd(data.total_earned_usd)],
          ["Available", usd(data.available_usd)],
        ].map(([label, value]) => (
          <div key={label} className="rounded-[var(--radius)] border border-border bg-sidebar p-4">
            <p className="text-xs uppercase tracking-wide text-foreground/60">{label}</p>
            <p className="mt-2 text-xl font-semibold">{value}</p>
          </div>
        ))}
      </div>

      <section className="rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
        <h3 className="text-sm font-medium">Balance</h3>
        <p className="mt-1 text-sm text-foreground/65">
          Available {usd(data.available_usd)}
          {data.reserved_usd > 0 ? ` · ${usd(data.reserved_usd)} reserved in pending withdrawals` : ""}
        </p>
        <button
          className="mt-3 inline-flex min-h-11 w-full items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-4 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-50 sm:w-auto"
          disabled={!canRedeem || isRedeeming}
          onClick={() => void redeem()}
          type="button"
        >
          {isRedeeming ? <LoaderCircle className="h-4 w-4 animate-spin" /> : null}
          Redeem to credit
        </button>
        {!canRedeem && data.min_redeem_usd > 0 ? (
          <p className="mt-2 text-xs text-foreground/60">Minimum to redeem: {usd(data.min_redeem_usd)}.</p>
        ) : null}
        {data.withdrawals_enabled ? (
          <p className="mt-2 text-xs text-foreground/60">Cash withdrawals are available in the Telegram bot.</p>
        ) : null}
      </section>

      {data.models.length > 0 ? (
        <section className="overflow-x-auto rounded-[var(--radius)] border border-border">
          <table className="w-full min-w-[28rem] text-left text-sm">
            <thead className="bg-sidebar text-xs uppercase text-foreground/60">
              <tr>
                <th className="px-3 py-2">Model</th>
                <th className="px-3 py-2">Markup</th>
                <th className="px-3 py-2">Your share</th>
                <th className="px-3 py-2">Earned</th>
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
