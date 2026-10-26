"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import Link from "next/link";
import { CalendarCheck2, Image as ImageIcon, LoaderCircle, TriangleAlert } from "lucide-react";
import { useI18n } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { notifyMeChanged } from "@/hooks/use-me";
import { usePolling } from "@/hooks/use-polling";
import { apiFetch, ApiError } from "@/lib/api";
import { browserTimeZone, formatInTimeZone } from "@/lib/timezone";
import type { BulkPlanJob } from "@/types/api";

export function BulkPlanProgress({ jobId, initialTotal, onFinished }: { jobId: string; initialTotal?: number; onFinished?: (job: BulkPlanJob | null) => void }) {
  const { t, timeZone, language } = useI18n();
  const { notify } = useToast();
  const [job, setJob] = useState<BulkPlanJob | null>(null);
  const [error, setError] = useState<string | null>(null);
  const finishedRef = useRef(false);
  const [finished, setFinished] = useState(false);
  const onFinishedRef = useRef(onFinished);
  const zone = timeZone || browserTimeZone();

  useEffect(() => {
    onFinishedRef.current = onFinished;
  }, [onFinished]);

  const finish = useCallback((result: BulkPlanJob | null) => {
    if (finishedRef.current) {
      return;
    }
    finishedRef.current = true;
    setFinished(true);
    onFinishedRef.current?.(result);
  }, []);

  const load = useCallback(async () => {
    try {
      const next = await apiFetch<BulkPlanJob>(`/posts/bulk-plan/${encodeURIComponent(jobId)}`);
      setJob(next);
      setError(null);
      if (next.status !== "running" && !finishedRef.current) {
        notifyMeChanged();
        if (next.status === "completed") {
          notify(t("month.doneToast", { count: next.completed }), "success");
        } else {
          notify(next.error || t("month.failed"), "error");
        }
        finish(next);
      }
    } catch (caughtError) {
      if (caughtError instanceof ApiError && caughtError.status === 404) {
        setError(t("month.notFound"));
        finish(null);
        return;
      }
      setError(caughtError instanceof ApiError ? caughtError.message : t("month.pollFailed"));
    }
  }, [finish, jobId, notify, t]);

  useEffect(() => {
    void load();
  }, [load]);

  usePolling({ enabled: !finished, intervalMs: 3000, callback: load });

  const total = job?.total ?? initialTotal ?? 0;
  const done = (job?.completed ?? 0) + (job?.failed ?? 0);
  const percent = total > 0 ? Math.min(100, Math.round((done / total) * 100)) : 0;
  const items = [...(job?.items ?? [])].sort((a, b) => (a.scheduled_at ?? "").localeCompare(b.scheduled_at ?? ""));

  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between gap-3 text-sm">
        <span className="flex items-center gap-2 font-medium text-foreground">
          {job?.status === "completed" ? (
            <CalendarCheck2 className="h-4 w-4 text-[var(--accent)]" />
          ) : job?.status === "failed" ? (
            <TriangleAlert className="h-4 w-4 text-[var(--destructive)]" />
          ) : (
            <LoaderCircle className="h-4 w-4 animate-spin" />
          )}
          {job?.status === "completed" ? t("month.completed") : job?.status === "failed" ? t("month.failed") : t("month.running")}
        </span>
        <span className="text-xs text-foreground/60">{t("month.progress", { done, total })}</span>
      </div>
      <div
        aria-label={t("month.progressLabel")}
        aria-valuemax={100}
        aria-valuemin={0}
        aria-valuenow={percent}
        className="h-2 w-full overflow-hidden rounded-full border border-border bg-background"
        role="progressbar"
      >
        <div className="h-full bg-[var(--accent)] transition-[width] duration-500" style={{ width: `${percent}%` }} />
      </div>
      {job?.failed ? <p className="text-xs text-[var(--destructive)]">{t("month.failedCount", { count: job.failed })}</p> : null}
      {job?.error ? <p className="text-xs text-[var(--destructive)]">{job.error}</p> : null}
      {error ? <p className="text-xs text-[var(--destructive)]">{error}</p> : null}

      {items.length > 0 ? (
        <ol className="space-y-2">
          {items.map((item, index) => (
            <li key={item.post_draft_id || `item-${index}`} className="rounded-[var(--radius-control)] border border-border bg-background px-3 py-2">
              <div className="flex items-center justify-between gap-2 text-xs text-foreground/60">
                <span className="font-medium text-foreground">
                  {item.scheduled_at ? formatInTimeZone(item.scheduled_at, zone, language) : t("month.notScheduled")}
                </span>
                <span className="flex items-center gap-1">
                  {item.image_id ? <ImageIcon aria-label={t("month.hasImage")} className="h-3.5 w-3.5" /> : null}
                  {item.post_draft_id ? `#${item.post_draft_id}` : null}
                </span>
              </div>
              {item.caption ? <p className="mt-1 line-clamp-2 break-words text-sm text-foreground/80">{item.caption}</p> : null}
              {item.error ? <p className="mt-1 text-xs text-[var(--destructive)]">{item.error}</p> : null}
            </li>
          ))}
        </ol>
      ) : null}

      <p className="text-xs text-foreground/60">
        {t("month.timesIn", { zone })}{" "}
        <Link className="font-medium text-[var(--accent)] underline" href="/gallery">
          {t("month.openPosts")}
        </Link>
      </p>
    </div>
  );
}
