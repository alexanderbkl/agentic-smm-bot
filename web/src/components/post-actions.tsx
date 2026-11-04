"use client";

import { forwardRef, useState } from "react";
import Link from "next/link";
import { CalendarClock, Info, LoaderCircle, Rocket } from "lucide-react";
import { useI18n } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { apiFetch, ApiError } from "@/lib/api";
import { browserTimeZone, formatInTimeZone, localInputToIso, nowAsLocalInput } from "@/lib/timezone";
import { cn } from "@/lib/utils";
import type { Client } from "@/types/api";

export type PostActionMode = "publish" | "schedule" | null;
type Platform = "instagram" | "tiktok" | "linkedin";

const PLATFORM_LABELS: Record<Platform, string> = { instagram: "Instagram", tiktok: "TikTok", linkedin: "LinkedIn" };

/** Platforms with a connected account; falls back to Instagram/TikTok when the client reports none. */
export function publishPlatforms(client: Client): { platforms: Platform[]; noneConnected: boolean } {
  const connected = (["instagram", "tiktok", "linkedin"] as const).filter((platform) => client[`${platform}_connected`] === true);
  return connected.length > 0 ? { platforms: [...connected], noneConnected: false } : { platforms: ["instagram", "tiktok"], noneConnected: true };
}

type PostActionsProps = {
  postId: number;
  client: Client;
  hasMedia: boolean;
  /** Creates the draft and attaches generated media on demand; returns the post draft ID to act on. */
  ensureDraft?: () => Promise<number>;
  mode: PostActionMode;
  onModeChange: (mode: PostActionMode) => void;
};

const chip =
  "inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border px-3 py-2 text-sm transition-colors disabled:opacity-60";

export const PostActions = forwardRef<HTMLDivElement, PostActionsProps>(function PostActions(
  { postId, client, hasMedia, ensureDraft, mode, onModeChange },
  ref,
) {
  const { t, timeZone, language } = useI18n();
  const { notify } = useToast();
  const [publishing, setPublishing] = useState<Platform | null>(null);
  const [scheduleValue, setScheduleValue] = useState("");
  const [isScheduling, setIsScheduling] = useState(false);
  const [scheduledAt, setScheduledAt] = useState<string | null>(null);
  const zone = timeZone || browserTimeZone();
  const { platforms, noneConnected } = publishPlatforms(client);

  const publish = async (platform: Platform) => {
    setPublishing(platform);
    try {
      const id = ensureDraft ? await ensureDraft() : postId;
      const response = await apiFetch<{ media_id?: string }>(`/posts/${id}/publish`, {
        method: "POST",
        body: JSON.stringify({ platform }),
      });
      notify(t("post.published", { platform: PLATFORM_LABELS[platform], id: response?.media_id ?? "" }), "success");
      onModeChange(null);
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("post.publishFailed"), "error");
    } finally {
      setPublishing(null);
    }
  };

  const schedule = async () => {
    const iso = scheduleValue ? localInputToIso(scheduleValue, zone) : null;
    if (!iso) {
      notify(t("post.chooseTime"), "error");
      return;
    }
    setIsScheduling(true);
    try {
      const id = ensureDraft ? await ensureDraft() : postId;
      await apiFetch<void>(`/posts/${id}/schedule`, {
        method: "POST",
        body: JSON.stringify({ scheduled_at: iso }),
      });
      setScheduledAt(iso);
      notify(t("post.scheduledFor", { date: formatInTimeZone(iso, zone, language) }), "success");
      onModeChange(null);
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("post.scheduleFailed"), "error");
    } finally {
      setIsScheduling(false);
    }
  };

  return (
    <div ref={ref} className="mt-4 scroll-mt-24 rounded-[var(--radius-control)] border border-[var(--accent)] bg-background p-3">
      <p className="text-xs font-medium uppercase tracking-wide text-foreground/60">{t("post.nextSteps")}</p>
      <div className="mt-2 flex flex-wrap gap-2">
        <button
          aria-expanded={mode === "publish"}
          className={cn(chip, mode === "publish" ? "border-[var(--accent)] bg-sidebar" : "border-border hover:bg-sidebar")}
          onClick={() => onModeChange(mode === "publish" ? null : "publish")}
          type="button"
        >
          <Rocket className="h-4 w-4" /> {t("post.publishNow")}
        </button>
        <button
          aria-expanded={mode === "schedule"}
          className={cn(chip, mode === "schedule" ? "border-[var(--accent)] bg-sidebar" : "border-border hover:bg-sidebar")}
          onClick={() => onModeChange(mode === "schedule" ? null : "schedule")}
          type="button"
        >
          <CalendarClock className="h-4 w-4" /> {t("post.schedule")}
        </button>
      </div>

      {scheduledAt ? (
        <p className="mt-2 text-xs text-[var(--accent)]">{t("post.scheduledFor", { date: formatInTimeZone(scheduledAt, zone, language) })}</p>
      ) : null}

      {!hasMedia && mode !== null ? (
        <p className="mt-3 flex items-start gap-2 text-xs text-foreground/70">
          <Info className="mt-0.5 h-3.5 w-3.5 shrink-0" /> {t("post.needsMedia")}
        </p>
      ) : null}

      {mode === "publish" ? (
        <div className="mt-3 space-y-2">
          {noneConnected ? <p className="text-xs text-foreground/60">{t("post.noAccounts")}</p> : null}
          <div className="grid gap-2 sm:grid-cols-2">
            {platforms.map((platform) => (
              <button
                key={platform}
                className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
                disabled={publishing !== null || (!hasMedia && platform !== "linkedin")}
                onClick={() => void publish(platform)}
                type="button"
              >
                {publishing === platform ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Rocket className="h-4 w-4" />}
                {t("post.publishTo", { platform: PLATFORM_LABELS[platform] })}
              </button>
            ))}
          </div>
        </div>
      ) : null}

      {mode === "schedule" ? (
        <div className="mt-3 space-y-2">
          <label className="block text-xs text-foreground/60" htmlFor={`schedule-${postId}`}>
            {t("post.scheduleLabel", { zone })}{" "}
            <Link className="underline hover:text-foreground" href="/settings">{t("post.changeTimezone")}</Link>
          </label>
          <div className="flex flex-col gap-2 sm:flex-row">
            <input
              className="min-h-11 w-full min-w-0 rounded-[var(--radius-control)] border border-border bg-input px-3 py-2 text-base text-foreground outline-none transition-colors focus:border-[var(--accent)] sm:flex-1 sm:text-sm"
              id={`schedule-${postId}`}
              min={nowAsLocalInput(zone)}
              onChange={(event) => setScheduleValue(event.target.value)}
              type="datetime-local"
              value={scheduleValue}
            />
            <button
              className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
              disabled={isScheduling || !scheduleValue}
              onClick={() => void schedule()}
              type="button"
            >
              {isScheduling ? <LoaderCircle className="h-4 w-4 animate-spin" /> : null}
              {t("post.saveSchedule")}
            </button>
          </div>
        </div>
      ) : null}
    </div>
  );
});
