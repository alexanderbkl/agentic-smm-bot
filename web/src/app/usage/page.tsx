"use client";

import { useEffect, useState } from "react";
import { useMe } from "@/hooks/use-me";
import { apiFetch, ApiError } from "@/lib/api";
import type { UsageResponse } from "@/types/api";

const PERIODS = [
  { key: "day", label: "Today" },
  { key: "week", label: "This week" },
  { key: "month", label: "This month" },
  { key: "total", label: "Total" },
] as const;

const KIND_LABELS: Record<string, string> = { text: "Text", image: "Images", video: "Videos" };

function usd(value: number) {
  return `$${value.toFixed(4)}`;
}

export default function UsagePage() {
  const { me } = useMe();
  const [usage, setUsage] = useState<UsageResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    apiFetch<UsageResponse>("/usage")
      .then(setUsage)
      .catch((caught) => setError(caught instanceof ApiError ? caught.message : "Failed to load usage."));
  }, []);

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <h2 className="text-xl font-semibold sm:text-2xl">Usage</h2>
        <div className="rounded-[var(--radius)] border border-border bg-sidebar px-4 py-2 text-sm">
          Remaining credit: <span className="font-semibold">{me ? usd(me.credit_balance_usd) : "…"}</span>
        </div>
      </div>
      {error ? <p className="text-sm text-red-500">{error}</p> : null}
      <div className="grid gap-3 sm:grid-cols-2 sm:gap-4 xl:grid-cols-4">
        {PERIODS.map(({ key, label }) => {
          const period = usage?.periods[key];
          return (
            <div key={key} className="rounded-[var(--radius)] border border-border bg-sidebar p-4">
              <p className="text-xs uppercase tracking-wide text-foreground/60">{label}</p>
              <p className="mt-2 text-2xl font-semibold">{period ? usd(period.total_usd) : "…"}</p>
              <ul className="mt-3 space-y-1 text-sm text-foreground/70">
                {period?.by_kind.length === 0 ? <li>No usage</li> : null}
                {period?.by_kind.map((k) => (
                  <li key={k.kind} className="flex justify-between">
                    <span>
                      {KIND_LABELS[k.kind] ?? k.kind} ({k.count})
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
