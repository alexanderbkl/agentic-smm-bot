"use client";

import { useCallback, useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { CheckCircle2, Flame, Lightbulb, LoaderCircle, Play, Sparkles, Zap } from "lucide-react";
import { EmptyState } from "@/components/empty-state";
import { useClient } from "@/contexts/client-context";
import { useI18n } from "@/contexts/i18n-context";
import { apiFetch, ApiError } from "@/lib/api";
import { getVariationText } from "@/lib/media";
import { formatDateTime } from "@/lib/utils";
import type { ContentSession, ContentSessionsResponse } from "@/types/api";

const PAGE_SIZE = 12;

export function ContentHistory() {
  const { activeClient } = useClient();
  const { t } = useI18n();
  const router = useRouter();
  const [sessions, setSessions] = useState<ContentSession[]>([]);
  const [total, setTotal] = useState(0);
  const [isLoading, setIsLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const clientId = activeClient?.id;

  const load = useCallback(
    async (offset: number) => {
      if (!clientId) {
        return;
      }
      setIsLoading(true);
      setError(null);
      try {
        const response = await apiFetch<ContentSessionsResponse>(
          `/clients/${clientId}/content-sessions?limit=${PAGE_SIZE}&offset=${offset}`,
        );
        const page = response?.sessions ?? [];
        setSessions((current) => (offset === 0 ? page : [...current, ...page]));
        setTotal(response?.total ?? page.length);
      } catch (caughtError) {
        setError(caughtError instanceof ApiError ? caughtError.message : t("history.loadFailed"));
      } finally {
        setIsLoading(false);
      }
    },
    [clientId, t],
  );

  useEffect(() => {
    setSessions([]);
    setTotal(0);
    void load(0);
  }, [load]);

  if (!activeClient) {
    return <EmptyState />;
  }

  return (
    <div className="mx-auto w-full max-w-5xl space-y-4">
      <div>
        <h2 className="text-2xl font-semibold text-foreground">{t("history.title")}</h2>
        <p className="mt-1 text-sm text-foreground/65">{t("history.subtitle", { name: activeClient.name })}</p>
      </div>

      {error ? (
        <div className="flex flex-wrap items-center gap-3 rounded-[var(--radius)] border border-red-500/40 bg-red-500/10 px-4 py-3 text-sm text-foreground">
          <span>{error}</span>
          <button
            className="min-h-9 rounded-[var(--radius-control)] border border-border px-3 py-1 hover:bg-background"
            onClick={() => void load(0)}
            type="button"
          >
            {t("history.retry")}
          </button>
        </div>
      ) : null}

      {!error && !isLoading && sessions.length === 0 ? (
        <div className="flex flex-col items-start gap-4 rounded-[var(--radius)] border border-border bg-sidebar p-6">
          <p className="text-sm text-foreground/70">{t("history.empty")}</p>
          <button
            className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)]"
            onClick={() => router.push("/app")}
            type="button"
          >
            <Sparkles className="h-4 w-4" /> {t("history.openEngine")}
          </button>
        </div>
      ) : null}

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {sessions.map((session) => {
          const isRoast = session.kind === "roast";
          const first = session.variations?.[0];
          const snippet = isRoast
            ? ((session.metadata?.critique ?? session.topic) as string).trim()
            : first
              ? getVariationText(first).trim()
              : "";
          return (
            <article key={session.id} className="flex min-w-0 flex-col gap-3 rounded-[var(--radius)] border border-border bg-sidebar p-4">
              <div className="flex items-center justify-between gap-2 text-xs text-foreground/60">
                <span className="inline-flex items-center gap-1">
                  {session.kind === "newsjack" ? <Zap className="h-3.5 w-3.5" /> : null}
                  {session.kind === "roast" ? <Flame className="h-3.5 w-3.5" /> : null}
                  {session.kind === "post_ideas" ? <Lightbulb className="h-3.5 w-3.5" /> : null}
                  {t(session.kind === "newsjack" ? "history.newsjack" : session.kind === "roast" ? "history.roast" : "history.ideas")}
                </span>
                {session.status === "completed" ? (
                  <span className="inline-flex items-center gap-1 text-[var(--accent)]">
                    <CheckCircle2 className="h-3.5 w-3.5" /> {t("history.completed")}
                  </span>
                ) : null}
              </div>
              <h3 className="line-clamp-2 break-words text-sm font-medium text-foreground">{session.topic}</h3>
              <p className="line-clamp-4 flex-1 whitespace-pre-wrap break-words text-sm text-foreground/70">
                {snippet || t("history.noPreview")}
              </p>
              <div className="flex items-center justify-between gap-2 text-xs text-foreground/60">
                <span>{formatDateTime(session.created_at)}</span>
                {!isRoast ? <span>{t("history.variationsCount", { count: session.variations?.length ?? 0 })}</span> : null}
              </div>
              <button
                className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)]"
                onClick={() => router.push(`/app?session=${session.id}`)}
                type="button"
              >
                <Play className="h-4 w-4" /> {t("history.resume")}
              </button>
            </article>
          );
        })}
      </div>

      {isLoading ? (
        <div className="flex items-center gap-2 text-sm text-foreground/70">
          <LoaderCircle className="h-4 w-4 animate-spin" /> {t("common.loading")}
        </div>
      ) : null}

      {!isLoading && sessions.length < total ? (
        <button
          className="min-h-11 rounded-[var(--radius-control)] border border-border px-4 py-2 text-sm text-foreground hover:bg-sidebar"
          onClick={() => void load(sessions.length)}
          type="button"
        >
          {t("history.loadMore")}
        </button>
      ) : null}
    </div>
  );
}
