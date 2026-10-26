"use client";

import { FolderOpenDot } from "lucide-react";
import { useT } from "@/contexts/i18n-context";

export function EmptyState() {
  const t = useT();
  return (
    <div className="flex min-h-[50dvh] flex-col items-center justify-center rounded-[var(--radius)] border border-dashed border-border bg-sidebar px-4 py-8 text-center sm:px-8">
      <FolderOpenDot className="h-10 w-10 text-foreground/40" />
      <h2 className="mt-4 text-xl font-semibold text-foreground">{t("empty.title")}</h2>
      <p className="mt-2 max-w-md text-sm text-foreground/65">{t("empty.description")}</p>
    </div>
  );
}
