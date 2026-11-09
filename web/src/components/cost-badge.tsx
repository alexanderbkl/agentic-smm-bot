"use client";

import { Tag } from "lucide-react";
import { useT } from "@/contexts/i18n-context";
import { formatUsd } from "@/hooks/use-pricing";

/** Shows what a generated asset cost; renders nothing when the cost is unknown. */
export function CostBadge({ cost, free }: { cost?: number | null; free?: boolean }) {
  const t = useT();
  if (free) {
    return (
      <span className="inline-flex items-center gap-1 rounded-full border border-border px-2 py-0.5 text-[11px] text-foreground/70">
        <Tag className="h-3 w-3" /> {t("upload.free")}
      </span>
    );
  }
  if (cost == null || cost <= 0) {
    return null;
  }
  return (
    <span className="inline-flex items-center gap-1 rounded-full border border-border px-2 py-0.5 text-[11px] text-foreground/70">
      <Tag className="h-3 w-3" /> {t("cost.badge", { cost: formatUsd(cost) })}
    </span>
  );
}
