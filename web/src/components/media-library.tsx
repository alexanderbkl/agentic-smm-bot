"use client";

import Link from "next/link";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Expand, Image as ImageIcon, LoaderCircle, RefreshCcw, Trash2, Video } from "lucide-react";
import { ConfirmModal } from "@/components/confirm-modal";
import { CostBadge } from "@/components/cost-badge";
import { EmptyState } from "@/components/empty-state";
import { MediaModal, type MediaModalItem } from "@/components/media-modal";
import { CostEstimate, VideoOptionsPicker, useVideoOptions } from "@/components/model-picker";
import { useClient } from "@/contexts/client-context";
import { useI18n } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { usePolling } from "@/hooks/use-polling";
import { notifyMeChanged } from "@/hooks/use-me";
import { apiFetch, ApiError } from "@/lib/api";
import { buildAuthenticatedMediaUrl } from "@/lib/media";
import { formatDateTime } from "@/lib/utils";
import type { GeneratedImage, GeneratedVideo, ImagesResponse, VideosResponse } from "@/types/api";

type MediaKind = "images" | "videos";
type LibraryItem = GeneratedImage | GeneratedVideo;
type StatusFilter = "all" | "ready" | "saved" | "generating" | "failed";

const actionButton =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background disabled:opacity-60";

const primaryButton =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60";

/** Image/video library for the active client, mirroring the bot's 🖼 Images and 🎬 Videos lists. */
export function MediaLibrary({ kind }: { kind: MediaKind }) {
  const { activeClient } = useClient();
  const { notify } = useToast();
  const { t } = useI18n();
  const videoOptions = useVideoOptions();
  const clientId = activeClient?.id;
  const [items, setItems] = useState<LibraryItem[]>([]);
  const [isLoading, setIsLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [filter, setFilter] = useState<StatusFilter>("all");
  const [modalItem, setModalItem] = useState<MediaModalItem | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<LibraryItem | null>(null);
  const [isDeleting, setIsDeleting] = useState(false);
  const [busyId, setBusyId] = useState<number | null>(null);
  const [animateId, setAnimateId] = useState<number | null>(null);
  const [isAnimating, setIsAnimating] = useState(false);
  // Videos started from this page are tracked until they finish, so the toast
  // can point at the 🎬 Videos library once it is ready.
  const pendingVideos = useRef(new Set<number>());
  const [pendingCount, setPendingCount] = useState(0);

  const load = useCallback(async () => {
    if (!clientId) {
      return;
    }
    if (kind === "images") {
      const response = await apiFetch<ImagesResponse>(`/images?client_id=${clientId}`);
      setItems(response.images ?? []);
    } else {
      const response = await apiFetch<VideosResponse>(`/videos?client_id=${clientId}`);
      setItems(response.videos ?? []);
    }
  }, [clientId, kind]);

  useEffect(() => {
    setItems([]);
    setError(null);
    setFilter("all");
    if (!clientId) {
      return;
    }
    let active = true;
    const run = async () => {
      setIsLoading(true);
      try {
        await load();
      } catch (caughtError) {
        if (active) {
          setError(caughtError instanceof ApiError ? caughtError.message : "");
        }
      } finally {
        if (active) {
          setIsLoading(false);
        }
      }
    };
    void run();
    return () => {
      active = false;
    };
  }, [clientId, load]);

  const anyGenerating = items.some((item) => item.status === "generating");

  usePolling({
    enabled: anyGenerating,
    intervalMs: 4000,
    callback: () => load().catch(() => undefined),
  });

  usePolling({
    enabled: pendingCount > 0,
    intervalMs: 5000,
    callback: async () => {
      for (const videoId of [...pendingVideos.current]) {
        try {
          const video = await apiFetch<GeneratedVideo>(`/videos/${videoId}`);
          if (video.status === "generating") {
            continue;
          }
          pendingVideos.current.delete(videoId);
          if (video.status === "cached" || video.status === "saved") {
            notify(t("library.videoReady"), "success", {
              actions: [{ label: t("library.openVideos"), onClick: () => { window.location.href = "/videos"; } }],
            });
          } else {
            notify(t("library.videoFailed"), "error");
          }
        } catch {
          pendingVideos.current.delete(videoId);
        }
      }
      setPendingCount(pendingVideos.current.size);
    },
  });

  const keep = async (item: LibraryItem) => {
    setBusyId(item.id);
    try {
      await apiFetch<void>(`/${kind}/${item.id}/keep`, {
        method: "POST",
        body: JSON.stringify({}),
      });
      setItems((current) =>
        current.map((entry) => (entry.id === item.id ? { ...entry, status: "saved" } : entry)),
      );
      notify(t(kind === "images" ? "library.imageKept" : "library.videoKept"), "success", {
        actions: [{ label: t("library.openPosts"), onClick: () => { window.location.href = "/gallery"; } }],
      });
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("library.keepFailed"), "error");
    } finally {
      setBusyId(null);
    }
  };

  const discard = async () => {
    if (!deleteTarget) {
      return;
    }
    setIsDeleting(true);
    try {
      await apiFetch<void>(`/${kind}/${deleteTarget.id}/discard`, { method: "POST" });
      setItems((current) => current.filter((entry) => entry.id !== deleteTarget.id));
      notify(t(kind === "images" ? "library.imageDiscarded" : "library.videoDiscarded"), "success");
      setDeleteTarget(null);
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("library.discardFailed"), "error");
    } finally {
      setIsDeleting(false);
    }
  };

  const animate = async (image: GeneratedImage) => {
    setIsAnimating(true);
    try {
      const created = await apiFetch<GeneratedVideo>("/videos", {
        method: "POST",
        body: JSON.stringify({
          image_id: image.id,
          language: activeClient?.language,
          model: videoOptions.provider || undefined,
          duration_seconds: videoOptions.duration,
        }),
      });
      pendingVideos.current.add(created.id);
      setPendingCount(pendingVideos.current.size);
      setAnimateId(null);
      notifyMeChanged();
      notify(t("library.videoStarted"), "success", {
        actions: [{ label: t("library.openVideos"), onClick: () => { window.location.href = "/videos"; } }],
      });
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("library.videoFailed"), "error");
    } finally {
      setIsAnimating(false);
    }
  };

  const filters: { value: StatusFilter; label: string }[] = [
    { value: "all", label: t("library.filterAll") },
    { value: "ready", label: t("library.filterReady") },
    { value: "saved", label: t("library.filterSaved") },
    { value: "generating", label: t("library.filterGenerating") },
    { value: "failed", label: t("library.filterFailed") },
  ];

  const visible = useMemo(() => {
    if (filter === "all") {
      return items;
    }
    return items.filter((item) => item.status === filter);
  }, [filter, items]);

  if (!activeClient) {
    return <EmptyState />;
  }

  const isImage = kind === "images";
  const title = isImage ? t("library.imagesTitle") : t("library.videosTitle");
  const subtitle = isImage
    ? t("library.imagesSubtitle", { name: activeClient.name })
    : t("library.videosSubtitle", { name: activeClient.name });

  return (
    <div className="mx-auto w-full max-w-6xl">
      <div className="mb-4 flex flex-wrap items-start justify-between gap-3 sm:mb-6">
        <div className="min-w-0">
          <h2 className="text-xl font-semibold text-foreground sm:text-2xl">{title}</h2>
          <p className="mt-1 text-sm text-foreground/65">{subtitle}</p>
        </div>
        <div className="flex flex-wrap gap-2">
          <button className={actionButton} onClick={() => void load()} type="button">
            <RefreshCcw className="h-4 w-4" /> {t("library.refresh")}
          </button>
          <Link className={primaryButton} href="/create">
            {isImage ? <ImageIcon className="h-4 w-4" /> : <Video className="h-4 w-4" />}
            {isImage ? t("library.createImage") : t("library.createVideo")}
          </Link>
        </div>
      </div>

      <div aria-label={t("library.filters")} className="mb-4 flex flex-wrap gap-2" role="group">
        {filters.map((entry) => (
          <button
            key={entry.value}
            aria-pressed={filter === entry.value}
            className={
              filter === entry.value
                ? "min-h-10 rounded-full border border-[var(--accent)] bg-background px-3 text-sm text-foreground"
                : "min-h-10 rounded-full border border-border px-3 text-sm text-foreground/70 transition-colors hover:bg-background hover:text-foreground"
            }
            onClick={() => setFilter(entry.value)}
            type="button"
          >
            {entry.label}
            {entry.value !== "all" ? (
              <span className="ml-1.5 text-xs text-foreground/50">
                {items.filter((item) => item.status === entry.value).length}
              </span>
            ) : null}
          </button>
        ))}
      </div>

      {error !== null ? (
        <div className="mb-4 rounded-[var(--radius)] border border-[var(--destructive)] px-4 py-3 text-sm text-[var(--destructive)]">
          {error || t("library.loadFailed")}
        </div>
      ) : null}

      {isLoading && items.length === 0 ? (
        <div className="flex min-h-64 items-center justify-center rounded-[var(--radius)] border border-border bg-sidebar text-foreground/70">
          <LoaderCircle className="mr-2 h-5 w-5 animate-spin" /> {t("library.loading")}
        </div>
      ) : null}

      {!isLoading || items.length > 0 ? (
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {visible.map((item) => {
            const mediaKind = kind;
            const canKeep = item.status === "cached" || (item.status === "saved" && !item.post_draft_id);
            return (
              <div key={item.id} className="min-w-0 rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <p className="truncate text-sm font-semibold text-foreground">
                      {isImage ? t("library.imageNumber", { id: item.id }) : t("library.videoNumber", { id: item.id })}
                    </p>
                    <p className="mt-0.5 text-xs text-foreground/60">{formatDateTime(item.created_at)}</p>
                  </div>
                  <span className="shrink-0 rounded-full border border-border px-2 py-0.5 text-[10px] uppercase tracking-wide text-foreground/60">
                    {t(`status.${item.status}`)}
                  </span>
                </div>

                {item.status === "generating" ? (
                  <div className="mt-3 flex min-h-40 items-center justify-center gap-2 rounded-[var(--radius-control)] border border-border bg-background text-sm text-foreground/70">
                    <LoaderCircle className="h-4 w-4 animate-spin" /> {t("library.generating")}
                  </div>
                ) : null}
                {item.status === "failed" ? (
                  <div className="mt-3 flex min-h-40 items-center justify-center rounded-[var(--radius-control)] border border-[var(--destructive)] bg-background px-3 text-center text-sm text-[var(--destructive)]">
                    {t("library.generationFailed")}
                  </div>
                ) : null}

                {item.url && item.status !== "generating" && item.status !== "failed" ? (
                  <button
                    aria-label={isImage ? t("media.enlarge") : t("media.videoPreview")}
                    className="mt-3 block w-full cursor-zoom-in overflow-hidden rounded-[var(--radius-control)] border border-border bg-background focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--accent)]"
                    onClick={() =>
                      setModalItem(
                        isImage
                          ? { kind: "images", media: item as GeneratedImage, alt: t("library.imageAlt", { id: item.id }) }
                          : { kind: "videos", media: item as GeneratedVideo },
                      )
                    }
                    type="button"
                  >
                    {isImage ? (
                      <img
                        alt={t("library.imageAlt", { id: item.id })}
                        className="max-h-72 w-full object-cover"
                        loading="lazy"
                        src={buildAuthenticatedMediaUrl(item, mediaKind) ?? ""}
                      />
                    ) : (
                      <video
                        className="max-h-72 w-full rounded-[var(--radius-control)]"
                        controls
                        preload="metadata"
                        src={buildAuthenticatedMediaUrl(item, mediaKind) ?? ""}
                      >
                        <track default kind="captions" label={t("media.generatedVideo")} srcLang="en" />
                      </video>
                    )}
                    <span className="sr-only">{t("media.enlarge")}</span>
                  </button>
                ) : null}

                {item.prompt ? (
                  <p className="mt-3 line-clamp-3 break-words text-xs leading-5 text-foreground/70">{item.prompt}</p>
                ) : null}

                <div className="mt-3 flex flex-wrap items-center gap-2">
                  <CostBadge cost={item.cost_usd} free={item.provider === "user_upload"} />
                  {item.post_draft_id ? (
                    <Link className="text-xs text-[var(--accent)] underline-offset-2 hover:underline" href="/gallery">
                      {t("library.inPost", { id: item.post_draft_id })}
                    </Link>
                  ) : null}
                </div>

                <div className="mt-3 flex flex-wrap gap-2 [&>button]:min-w-[6.5rem] [&>button]:flex-1 [&>button]:whitespace-nowrap">
                  {canKeep ? (
                    <button className={primaryButton} disabled={busyId === item.id} onClick={() => void keep(item)} type="button">
                      {busyId === item.id ? <LoaderCircle className="h-4 w-4 animate-spin" /> : null}
                      {t("library.keep")}
                    </button>
                  ) : null}
                  {isImage && item.status !== "generating" && item.status !== "failed" ? (
                    <button
                      aria-expanded={animateId === item.id}
                      className={actionButton}
                      onClick={() => setAnimateId((current) => (current === item.id ? null : item.id))}
                      type="button"
                    >
                      <Video className="h-4 w-4" /> {t("library.animate")}
                    </button>
                  ) : null}
                  {item.url ? (
                    <button
                      className={actionButton}
                      onClick={() =>
                        setModalItem(
                          isImage
                            ? { kind: "images", media: item as GeneratedImage, alt: t("library.imageAlt", { id: item.id }) }
                            : { kind: "videos", media: item as GeneratedVideo },
                        )
                      }
                      type="button"
                    >
                      <Expand className="h-4 w-4" /> {t("library.view")}
                    </button>
                  ) : null}
                  <button
                    className={`${actionButton} !border-[var(--destructive)] text-[var(--destructive)]`}
                    onClick={() => setDeleteTarget(item)}
                    type="button"
                  >
                    <Trash2 className="h-4 w-4" /> {t("library.discard")}
                  </button>
                </div>

                {isImage && animateId === item.id ? (
                  <div className="mt-3 space-y-3 rounded-[var(--radius-control)] border border-border bg-background p-3">
                    <VideoOptionsPicker disabled={isAnimating} options={videoOptions} />
                    <CostEstimate cost={videoOptions.estimate} insufficient={videoOptions.insufficient} />
                    <button
                      className={primaryButton}
                      disabled={isAnimating || videoOptions.insufficient}
                      onClick={() => void animate(item as GeneratedImage)}
                      type="button"
                    >
                      {isAnimating ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Video className="h-4 w-4" />}
                      {t("library.animateNow")}
                    </button>
                  </div>
                ) : null}
              </div>
            );
          })}
        </div>
      ) : null}

      {!isLoading && visible.length === 0 ? (
        <div className="rounded-[var(--radius)] border border-dashed border-border bg-sidebar px-6 py-10 text-center">
          <p className="text-sm text-foreground/65">
            {items.length === 0
              ? isImage
                ? t("library.imagesEmpty")
                : t("library.videosEmpty")
              : t("library.filterEmpty")}
          </p>
          {items.length === 0 ? (
            <Link className={`${primaryButton} mt-4`} href="/create">
              {isImage ? <ImageIcon className="h-4 w-4" /> : <Video className="h-4 w-4" />}
              {isImage ? t("library.createImage") : t("library.createVideo")}
            </Link>
          ) : null}
        </div>
      ) : null}

      {modalItem ? <MediaModal item={modalItem} onClose={() => setModalItem(null)} /> : null}
      <ConfirmModal
        cancelLabel={t("common.cancel")}
        confirmLabel={t("common.delete")}
        description={isImage ? t("library.deleteImageDescription") : t("library.deleteVideoDescription")}
        isBusy={isDeleting}
        onCancel={() => setDeleteTarget(null)}
        onConfirm={() => void discard()}
        open={deleteTarget !== null}
        title={isImage ? t("library.deleteImageTitle") : t("library.deleteVideoTitle")}
      />
    </div>
  );
}
