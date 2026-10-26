"use client";

import { useEffect, useState } from "react";
import { useT } from "@/contexts/i18n-context";
import { useMe } from "@/hooks/use-me";
import { apiFetch, ApiError } from "@/lib/api";
import type { UsageResponse } from "@/types/api";

const PERIODS = [
  { key: "day", label: "usage.today" },
  { key: "week", label: "usage.week" },
  { key: "month", label: "usage.month" },
  { key: "total", label: "usage.total" },
] as const;

const KIND_LABELS = { text: "usage.kind.text", image: "usage.kind.image", video: "usage.kind.video" } as const;

function usd(value: number) {
  return `$${value.toFixed(4)}`;
}

export default function UsagePage() {
  const t = useT();
  const { me } = useMe();
  const [usage, setUsage] = useState<UsageResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    apiFetch<UsageResponse>("/usage")
      .then(setUsage)
      .catch((caught) => setError(caught instanceof ApiError ? caught.message : t("usage.loadFailed")));
  }, [t]);

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <h2 className="text-xl font-semibold sm:text-2xl">{t("usage.title")}</h2>
        <div className="rounded-[var(--radius)] border border-border bg-sidebar px-4 py-2 text-sm">
          {t("usage.remaining")} <span className="font-semibold">{me ? usd(me.credit_balance_usd) : "…"}</span>
        </div>
      </div>
      {error ? <p className="text-sm text-red-500">{error}</p> : null}
      <div className="grid gap-3 sm:grid-cols-2 sm:gap-4 xl:grid-cols-4">
        {PERIODS.map(({ key, label }) => {
          const period = usage?.periods[key];
          return (
            <div key={key} className="rounded-[var(--radius)] border border-border bg-sidebar p-4">
              <p className="text-xs uppercase tracking-wide text-foreground/60">{t(label)}</p>
              <p className="mt-2 text-2xl font-semibold">{period ? usd(period.total_usd) : "…"}</p>
              <ul className="mt-3 space-y-1 text-sm text-foreground/70">
                {period?.by_kind.length === 0 ? <li>{t("usage.none")}</li> : null}
                {period?.by_kind.map((k) => (
                  <li key={k.kind} className="flex justify-between">
                    <span>
                      {k.kind in KIND_LABELS ? t(KIND_LABELS[k.kind]) : k.kind} ({k.count})
                    </span>
                    <span>{usd(k.cost_usd)}</span>
                  </li>
                ))}
              </ul>
            </div>
          );
        })}
      </div>
    </div>
  );
}
