"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  Captions,
  CheckCircle2,
  Clapperboard,
  Download,
  Film,
  LoaderCircle,
  Play,
  Receipt,
  Sparkles,
  Trash2,
  Type,
  Upload,
  X,
} from "lucide-react";
import { useClient } from "@/contexts/client-context";
import { useT } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { usePolling } from "@/hooks/use-polling";
import { apiFetch, ApiError } from "@/lib/api";
import { buildVideoProjectMediaUrl } from "@/lib/media";
import { uploadVideoInChunks } from "@/lib/video-upload";
import { cn, formatDateTime } from "@/lib/utils";
import type {
  VideoProject,
  VideoProjectListResponse,
  VideoProjectShort,
  VideoShortsLength,
  VideoShortsOptions,
} from "@/types/api";

type Tab = "overview" | "transcript" | "captions";

const SHORTS_LENGTHS: VideoShortsLength[] = ["auto", "under_30s", "30s_1m", "1m_2m", "2m_3m"];
const SHORTS_COUNTS = [0, 1, 2, 3, 4, 5];
const DEFAULT_SHORTS_OPTIONS: VideoShortsOptions = { length: "auto", count: 0 };

const cardClass = "rounded-[var(--radius)] border border-border bg-sidebar";

function formatDuration(seconds: number) {
  if (!Number.isFinite(seconds) || seconds <= 0) {
    return "0:00";
  }
  const total = Math.round(seconds);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  return h > 0 ? `${h}:${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}` : `${m}:${String(s).padStart(2, "0")}`;
}

function formatBytes(bytes: number) {
  if (!bytes) return "—";
  const units = ["B", "KB", "MB", "GB"];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return `${value.toFixed(unit === 0 ? 0 : 1)} ${units[unit]}`;
}

// formatUSD keeps at least two and at most four decimals: $0.10, $0.05,
// $0.0333 — the same shape the bot uses for a studio charge.
function formatUSD(amount: number) {
  if (!Number.isFinite(amount) || amount <= 0) return "$0.00";
  const trimmed = amount.toFixed(4).replace(/0+$/, "");
  const [whole, fraction = ""] = trimmed.split(".");
  return `$${whole}.${fraction.padEnd(2, "0")}`;
}

// readVideoDuration pulls the metadata duration of a local file, so the
// upload panel can show what processing will cost before the bytes are sent.
function readVideoDuration(file: File) {
  return new Promise<number>((resolve) => {
    const url = URL.createObjectURL(file);
    const video = document.createElement("video");
    const done = (seconds: number) => {
      URL.revokeObjectURL(url);
      resolve(seconds);
    };
    video.preload = "metadata";
    video.onloadedmetadata = () => done(Number.isFinite(video.duration) ? video.duration : 0);
    video.onerror = () => done(0);
    video.src = url;
  });
}

export function VideoStudio() {
  const t = useT();
  const { notify } = useToast();
  const { clients, activeClientId } = useClient();
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const [projects, setProjects] = useState<VideoProject[]>([]);
  const [selectedId, setSelectedId] = useState<number | null>(null);
  const [detail, setDetail] = useState<VideoProject | null>(null);
  const [isLoading, setIsLoading] = useState(true);
  const [isUploading, setIsUploading] = useState(false);
  const [uploadPercent, setUploadPercent] = useState<number | null>(null);
  const [uploadClientId, setUploadClientId] = useState<string>(activeClientId ? String(activeClientId) : "");
  const [titleDraft, setTitleDraft] = useState("");
  const [isSavingTitle, setIsSavingTitle] = useState(false);
  const [renderingKey, setRenderingKey] = useState<string | null>(null);
  const [tab, setTab] = useState<Tab>("overview");
  const [isDragging, setIsDragging] = useState(false);
  const [shortsOptions, setShortsOptions] = useState<VideoShortsOptions>(DEFAULT_SHORTS_OPTIONS);
  const [pricePerMinute, setPricePerMinute] = useState(0.01);
  const [estimateSeconds, setEstimateSeconds] = useState<number | null>(null);

  const loadProjects = useCallback(async () => {
    try {
      const response = await apiFetch<VideoProjectListResponse>("/video-projects?limit=60");
      setProjects(response.projects ?? []);
      if (response.price_per_minute_usd && response.price_per_minute_usd > 0) {
        setPricePerMinute(response.price_per_minute_usd);
      }
      setSelectedId((current) => {
        if (current && response.projects.some((project) => project.id === current)) {
          return current;
        }
        return response.projects[0]?.id ?? null;
      });
    } catch (error) {
      if (error instanceof ApiError && error.status === 501) {
        notify(t("videoStudio.notConfigured"), "error");
      }
    } finally {
      setIsLoading(false);
    }
  }, [notify, t]);

  const loadDetail = useCallback(async (id: number) => {
    try {
      const project = await apiFetch<VideoProject>(`/video-projects/${id}`);
      setDetail(project);
      setTitleDraft(project.title);
    } catch {
      setDetail(null);
    }
  }, []);

  useEffect(() => {
    void loadProjects();
  }, [loadProjects]);

  useEffect(() => {
    if (selectedId) {
      void loadDetail(selectedId);
    } else {
      setDetail(null);
    }
  }, [loadDetail, selectedId]);

  const active = useMemo(
    () => projects.some((project) => project.status === "queued" || project.status === "processing" || project.status === "uploaded"),
    [projects],
  );

  const chargedTotal = useMemo(
    () => projects.reduce((sum, project) => sum + (project.charged_usd || 0), 0),
    [projects],
  );

  usePolling({
    enabled: active,
    intervalMs: 4000,
    callback: async () => {
      await loadProjects();
      if (selectedId) {
        await loadDetail(selectedId);
      }
    },
  });

  const upload = useCallback(
    async (file: File) => {
      setIsUploading(true);
      setEstimateSeconds(null);
      // Metadata only, read locally while the bytes go up: the panel can
      // then show what the upload will cost before the server answers.
      void readVideoDuration(file).then((seconds) => {
        if (seconds > 0) setEstimateSeconds(seconds);
      });
      try {
        setUploadPercent(0);
        // Chunked so no request exceeds the proxy's body limit; the server
        // checks size, client and queue before any bytes are sent.
        const project = await uploadVideoInChunks(file, {
          clientId: uploadClientId ? Number(uploadClientId) : null,
          shorts: shortsOptions,
          onProgress: (sent, total) => {
            setUploadPercent(total > 0 ? Math.min(100, Math.floor((sent / total) * 100)) : null);
          },
        });
        notify(
          project && project.charged_usd > 0
            ? t("videoStudio.uploadedCharged", { amount: formatUSD(project.charged_usd) })
            : t("videoStudio.uploaded"),
          "success",
        );
        await loadProjects();
        if (project) {
          setSelectedId(project.id);
        }
        setTab("overview");
      } catch (error) {
        const message =
          error instanceof ApiError && error.status === 413
            ? t("videoStudio.tooLarge")
            : error instanceof ApiError && error.status === 429
              ? t("videoStudio.queueFull")
              : t("videoStudio.uploadFailed");
        notify(message, "error");
      } finally {
        setIsUploading(false);
        setUploadPercent(null);
        setEstimateSeconds(null);
        if (fileInputRef.current) {
          fileInputRef.current.value = "";
        }
      }
    },
    [loadProjects, notify, shortsOptions, t, uploadClientId],
  );

  const onFiles = useCallback(
    (files: FileList | null) => {
      const file = files?.[0];
      if (!file) return;
      if (!file.type.startsWith("video/") && !/\.(mp4|mov|m4v|webm|mkv|avi)$/i.test(file.name)) {
        notify(t("videoStudio.invalidFile"), "error");
        return;
      }
      void upload(file);
    },
    [notify, t, upload],
  );

  const removeProject = useCallback(
    async (id: number) => {
      if (!window.confirm(t("videoStudio.deleteConfirm"))) {
        return;
      }
      try {
        await apiFetch<void>(`/video-projects/${id}`, { method: "DELETE" });
        notify(t("videoStudio.deleted"), "success");
        setDetail(null);
        setSelectedId(null);
        await loadProjects();
      } catch {
        notify(t("videoStudio.deleteFailed"), "error");
      }
    },
    [loadProjects, notify, t],
  );

  const saveTitle = useCallback(async () => {
    if (!detail) return;
    const title = titleDraft.trim();
    if (!title || title === detail.title) return;
    setIsSavingTitle(true);
    try {
      const updated = await apiFetch<VideoProject>(`/video-projects/${detail.id}`, {
        method: "PATCH",
        body: JSON.stringify({ title }),
      });
      setDetail(updated);
      setProjects((current) => current.map((project) => (project.id === updated.id ? updated : project)));
    } catch {
      notify(t("videoStudio.renameFailed"), "error");
    } finally {
      setIsSavingTitle(false);
    }
  }, [detail, notify, t, titleDraft]);

  const renderShort = useCallback(
    async (short: VideoProjectShort, language: string) => {
      if (!detail) return;
      const key = `${short.index}:${language}`;
      setRenderingKey(key);
      try {
        const updated = await apiFetch<VideoProject>(`/video-projects/${detail.id}/shorts/${short.index}/renders`, {
          method: "POST",
          body: JSON.stringify({ language }),
        });
        setDetail(updated);
        notify(t("videoStudio.renderDone", { language }), "success");
      } catch {
        notify(t("videoStudio.renderFailed"), "error");
      } finally {
        setRenderingKey(null);
      }
    },
    [detail, notify, t],
  );

  const copyTranscript = useCallback(async () => {
    if (!detail?.transcript) return;
    try {
      await navigator.clipboard.writeText(detail.transcript);
      notify(t("videoStudio.copied"), "success");
    } catch {
      notify(t("videoStudio.copyFailed"), "error");
    }
  }, [detail, notify, t]);

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <p className="inline-flex items-center gap-2 text-xs uppercase tracking-[0.18em] text-foreground/60">
            <Clapperboard className="h-4 w-4" aria-hidden="true" />
            {t("videoStudio.eyebrow")}
          </p>
          <h1 className="mt-2 text-2xl font-semibold text-foreground sm:text-3xl">{t("videoStudio.title")}</h1>
          <p className="mt-2 max-w-2xl text-sm text-foreground/70">{t("videoStudio.subtitle")}</p>
        </div>
      </header>

      <section
        className={cn(
          cardClass,
          "relative overflow-hidden p-5 transition-colors sm:p-6",
          isDragging && "border-[var(--accent)] bg-[color-mix(in_srgb,var(--accent)_8%,var(--bg))]",
        )}
        onDragEnter={(event) => {
          event.preventDefault();
          setIsDragging(true);
        }}
        onDragLeave={(event) => {
          event.preventDefault();
          setIsDragging(false);
        }}
        onDragOver={(event) => event.preventDefault()}
        onDrop={(event) => {
          event.preventDefault();
          setIsDragging(false);
          onFiles(event.dataTransfer.files);
        }}
      >
        <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex items-start gap-3">
            <span className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-full bg-[var(--accent)]/15 text-[var(--accent)]">
              <Upload className="h-5 w-5" aria-hidden="true" />
            </span>
            <div>
              <h2 className="text-base font-semibold text-foreground">{t("videoStudio.uploadTitle")}</h2>
              <p className="mt-1 max-w-xl text-sm text-foreground/70">{t("videoStudio.uploadHint")}</p>
              <p className="mt-1 max-w-xl text-sm text-foreground/70">{t("videoStudio.priceNote")}</p>
              {estimateSeconds && estimateSeconds > 0 ? (
                <p className="mt-1 max-w-xl text-sm font-medium text-foreground">
                  {t("videoStudio.estimate", {
                    amount: formatUSD((estimateSeconds / 60) * pricePerMinute),
                    duration: formatDuration(estimateSeconds),
                  })}
                </p>
              ) : null}
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <label className="flex items-center gap-2 text-xs text-foreground/70">
              {t("videoStudio.clientLabel")}
              <select
                className="min-h-10 rounded-[var(--radius-control)] border border-border bg-background px-2 text-sm text-foreground"
                onChange={(event) => setUploadClientId(event.target.value)}
                value={uploadClientId}
              >
                <option value="">{t("videoStudio.noClient")}</option>
                {clients.map((client) => (
                  <option key={client.id} value={String(client.id)}>
                    {client.name}
                  </option>
                ))}
              </select>
            </label>
            <button
              className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
              disabled={isUploading}
              onClick={() => fileInputRef.current?.click()}
              type="button"
            >
              {isUploading ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Upload className="h-4 w-4" />}
              {isUploading
                ? uploadPercent !== null
                  ? `${t("videoStudio.uploading")} ${uploadPercent}%`
                  : t("videoStudio.uploading")
                : t("videoStudio.chooseFile")}
            </button>
            <input
              accept="video/*,.mp4,.mov,.m4v,.webm,.mkv,.avi"
              className="hidden"
              onChange={(event) => onFiles(event.target.files)}
              ref={fileInputRef}
              type="file"
            />
          </div>
        </div>
        <ShortsOptionsPicker
          disabled={isUploading}
          onChange={(patch) => setShortsOptions((current) => ({ ...current, ...patch }))}
          value={shortsOptions}
        />
        <p className="mt-3 text-xs text-foreground/50">{t("videoStudio.dragHint")}</p>
      </section>

      <div className="grid gap-6 lg:grid-cols-[minmax(260px,340px)_1fr]">
        <section className="space-y-3">
          <div className="flex items-center justify-between gap-2">
            <h2 className="text-sm font-semibold text-foreground">{t("videoStudio.projects")}</h2>
            <span className="text-xs text-foreground/60">
              {projects.length}
              {chargedTotal > 0 ? ` · ${t("videoStudio.chargedTotal", { amount: formatUSD(chargedTotal) })}` : ""}
            </span>
          </div>
          {isLoading ? (
            <div className={cn(cardClass, "flex items-center gap-2 p-4 text-sm text-foreground/70")}>
              <LoaderCircle className="h-4 w-4 animate-spin" /> {t("common.loading")}
            </div>
          ) : null}
          {!isLoading && projects.length === 0 ? (
            <div className={cn(cardClass, "p-5 text-sm text-foreground/70")}>
              <Film className="mb-2 h-6 w-6 text-foreground/40" aria-hidden="true" />
              {t("videoStudio.empty")}
            </div>
          ) : null}
          <div className="space-y-2">
            {projects.map((project) => (
              <button
                aria-pressed={selectedId === project.id}
                className={cn(
                  "w-full overflow-hidden rounded-[var(--radius)] border text-left transition-colors",
                  selectedId === project.id
                    ? "border-[var(--accent)] bg-background"
                    : "border-border bg-sidebar hover:bg-background",
                )}
                key={project.id}
                onClick={() => setSelectedId(project.id)}
                type="button"
              >
                <div className="flex gap-3 p-3">
                  <div className="relative h-16 w-24 shrink-0 overflow-hidden rounded-[calc(var(--radius)-4px)] bg-background">
                    {project.assets.poster_url ? (
                                  <img
                        alt=""
                        className="h-full w-full object-cover"
                        src={buildVideoProjectMediaUrl(project.assets.poster_url)}
                      />
                    ) : (
                      <div className="flex h-full items-center justify-center text-foreground/30">
                        <Film className="h-5 w-5" />
                      </div>
                    )}
                    <span className="absolute bottom-1 right-1 rounded bg-black/70 px-1 py-0.5 text-[10px] text-white">
                      {formatDuration(project.duration_seconds)}
                    </span>
                  </div>
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-sm font-medium text-foreground">{project.title}</p>
                    <p className="mt-1 text-xs text-foreground/60">{formatDateTime(project.created_at)}</p>
                    <div className="mt-1 flex flex-wrap items-center gap-1.5">
                      <StatusBadge project={project} />
                      <ChargeBadge project={project} />
                    </div>
                  </div>
                </div>
                {project.status === "processing" || project.status === "queued" ? (
                  <div className="h-1 w-full bg-border">
                    <div
                      className="h-1 bg-[var(--accent)] transition-all"
                      style={{ width: `${Math.max(5, project.progress)}%` }}
                    />
                  </div>
                ) : null}
              </button>
            ))}
          </div>
        </section>

        <section className="min-w-0">
          {!detail ? (
            <div className={cn(cardClass, "flex min-h-64 flex-col items-center justify-center p-8 text-center text-sm text-foreground/60")}>
              <Sparkles className="mb-3 h-7 w-7 text-foreground/40" aria-hidden="true" />
              {t("videoStudio.selectProject")}
            </div>
          ) : (
            <ProjectDetail
              detail={detail}
              onCopyTranscript={copyTranscript}
              onDelete={() => void removeProject(detail.id)}
              onRenderShort={renderShort}
              onSaveTitle={() => void saveTitle()}
              pricePerMinute={pricePerMinute}
              renderingKey={renderingKey}
              setTab={setTab}
              setTitleDraft={setTitleDraft}
              tab={tab}
              titleDraft={titleDraft}
              isSavingTitle={isSavingTitle}
            />
          )}
        </section>
      </div>
    </div>
  );
}

function useShortsLabels() {
  const t = useT();
  return useMemo(
    () => ({
      length: (length: VideoShortsLength) => t(`videoStudio.length.${length}` as const),
      count: (count: number) => (count > 0 ? String(count) : t("videoStudio.count.auto")),
    }),
    [t],
  );
}

function ShortsOptionsPicker({
  value,
  onChange,
  disabled,
}: {
  value: VideoShortsOptions;
  onChange: (patch: Partial<VideoShortsOptions>) => void;
  disabled: boolean;
}) {
  const t = useT();
  const labels = useShortsLabels();
  const chip = (selected: boolean) =>
    cn(
      "inline-flex min-h-10 min-w-10 items-center justify-center rounded-[var(--radius-control)] border px-3 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent)] disabled:opacity-50",
      selected
        ? "border-[var(--accent)] bg-[color-mix(in_srgb,var(--accent)_12%,var(--bg))] text-foreground"
        : "border-border text-foreground/70 hover:bg-background",
    );
  return (
    <div className="mt-4 grid gap-4 border-t border-border pt-4 md:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
      <fieldset className="min-w-0">
        <legend className="text-xs font-medium text-foreground/80">{t("videoStudio.shortsLength")}</legend>
        <div className="mt-2 flex flex-wrap gap-1.5">
          {SHORTS_LENGTHS.map((length) => (
            <button
              aria-pressed={value.length === length}
              className={chip(value.length === length)}
              disabled={disabled}
              key={length}
              onClick={() => onChange({ length })}
              type="button"
            >
              {labels.length(length)}
            </button>
          ))}
        </div>
      </fieldset>
      <fieldset className="min-w-0">
        <legend className="text-xs font-medium text-foreground/80">{t("videoStudio.shortsCount")}</legend>
        <div className="mt-2 flex flex-wrap gap-1.5">
          {SHORTS_COUNTS.map((count) => (
            <button
              aria-pressed={value.count === count}
              className={chip(value.count === count)}
              disabled={disabled}
              key={count}
              onClick={() => onChange({ count })}
              type="button"
            >
              {labels.count(count)}
            </button>
          ))}
        </div>
      </fieldset>
      <p className="text-xs text-foreground/60 md:col-span-2">{t("videoStudio.shortsHint")}</p>
    </div>
  );
}

function StatusBadge({ project }: { project: VideoProject }) {
  const t = useT();
  const labels: Record<VideoProject["status"], string> = {
    uploaded: t("videoStudio.status.uploaded"),
    queued: t("videoStudio.status.queued"),
    processing: t("videoStudio.status.processing"),
    ready: t("videoStudio.status.ready"),
    failed: t("videoStudio.status.failed"),
  };
  const tone =
    project.status === "ready"
      ? "border-[var(--accent)] text-[var(--accent)]"
      : project.status === "failed"
        ? "border-[var(--destructive)] text-[var(--destructive)]"
        : "border-border text-foreground/70";
  return (
    <span className={cn("inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] uppercase tracking-wide", tone)}>
      {project.status === "ready" ? <CheckCircle2 className="h-3 w-3" /> : null}
      {project.status === "failed" ? <AlertTriangle className="h-3 w-3" /> : null}
      {project.status === "processing" || project.status === "queued" ? <LoaderCircle className="h-3 w-3 animate-spin" /> : null}
      {labels[project.status]}
      {project.status === "processing" ? ` · ${project.progress}%` : null}
      {project.status === "processing" && project.stage ? ` · ${project.stage}` : null}
    </span>
  );
}

// ChargeBadge is the per-video price, visible from the moment the upload is
// accepted (the charge happens at creation, not when processing ends).
function ChargeBadge({ project }: { project: VideoProject }) {
  const t = useT();
  if (!project.charged_usd || project.charged_usd <= 0) {
    return null;
  }
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] tracking-wide",
        project.refunded ? "border-border text-foreground/50" : "border-border text-foreground/80",
      )}
    >
      <Receipt className="h-3 w-3" aria-hidden="true" />
      {formatUSD(project.charged_usd)}
      {project.refunded ? <span>· {t("videoStudio.refunded")}</span> : null}
    </span>
  );
}

function ProjectDetail({
  detail,
  tab,
  setTab,
  titleDraft,
  setTitleDraft,
  onSaveTitle,
  isSavingTitle,
  onDelete,
  onRenderShort,
  renderingKey,
  onCopyTranscript,
  pricePerMinute,
}: {
  detail: VideoProject;
  tab: Tab;
  setTab: (tab: Tab) => void;
  titleDraft: string;
  setTitleDraft: (value: string) => void;
  onSaveTitle: () => void;
  isSavingTitle: boolean;
  onDelete: () => void;
  onRenderShort: (short: VideoProjectShort, language: string) => Promise<void>;
  renderingKey: string | null;
  onCopyTranscript: () => Promise<void>;
  pricePerMinute: number;
}) {
  const t = useT();
  const tabs: { key: Tab; label: string; icon: typeof Film }[] = [
    { key: "overview", label: t("videoStudio.tab.overview"), icon: Sparkles },
    { key: "transcript", label: t("videoStudio.tab.transcript"), icon: Captions },
    { key: "captions", label: t("videoStudio.tab.captions"), icon: Download },
  ];
  const preview = buildVideoProjectMediaUrl(detail.assets.preview_url || detail.assets.subtitled_url || detail.assets.source_url);

  return (
    <div className={cn(cardClass, "overflow-hidden")}>
      <div className="border-b border-border p-4 sm:p-5">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0 flex-1">
            <input
              aria-label={t("videoStudio.renameLabel")}
              className="w-full rounded-[var(--radius-control)] border border-transparent bg-transparent px-1 py-1 text-lg font-semibold text-foreground transition-colors hover:border-border focus:border-[var(--accent)] focus:outline-none"
              onBlur={onSaveTitle}
              onChange={(event) => setTitleDraft(event.target.value)}
              value={titleDraft}
            />
            <p className="mt-1 px-1 text-xs text-foreground/60">
              {detail.source_filename} · {formatBytes(detail.source_size_bytes)} · {formatDuration(detail.duration_seconds)}
              {detail.language ? ` · ${detail.language.toUpperCase()}` : ""}
              {isSavingTitle ? ` · ${t("videoStudio.saving")}` : ""}
            </p>
            <div className="mt-2 flex flex-wrap items-center gap-1.5 px-1">
              <StatusBadge project={detail} />
              <ChargeBadge project={detail} />
            </div>
            {detail.charged_usd > 0 ? (
              <p className="mt-2 px-1 text-xs text-foreground/60">
                {detail.refunded
                  ? t("videoStudio.refundedLine", { amount: formatUSD(detail.charged_usd) })
                  : t("videoStudio.chargeLine", {
                      amount: formatUSD(detail.charged_usd),
                      duration: formatDuration(detail.duration_seconds),
                      rate: formatUSD(pricePerMinute),
                    })}
              </p>
            ) : null}
          </div>
          <div className="flex items-center gap-2">
            {detail.assets.source_url ? (
              <a
                className="inline-flex min-h-10 items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-xs font-medium text-foreground/80 hover:bg-background"
                href={buildVideoProjectMediaUrl(detail.assets.source_url, { download: true })}
              >
                <Download className="h-3.5 w-3.5" /> {t("videoStudio.source")}
              </a>
            ) : null}
            <button
              aria-label={t("common.delete")}
              className="inline-flex min-h-10 items-center justify-center rounded-[var(--radius-control)] border border-border px-3 text-foreground/70 transition-colors hover:border-[var(--destructive)] hover:text-[var(--destructive)]"
              onClick={onDelete}
              type="button"
            >
              <Trash2 className="h-4 w-4" />
            </button>
          </div>
        </div>

        {detail.status === "failed" ? (
          <p className="mt-3 rounded-[var(--radius-control)] border border-[var(--destructive)] bg-[color-mix(in_srgb,var(--destructive)_10%,var(--bg))] p-3 text-xs text-foreground">
            {t("videoStudio.failedHint")}
            {detail.error_message ? <span className="mt-1 block text-foreground/70">{detail.error_message}</span> : null}
          </p>
        ) : null}
        {detail.status === "processing" || detail.status === "queued" ? (
          <div className="mt-3">
            <div className="flex items-center justify-between text-xs text-foreground/70">
              <span className="inline-flex items-center gap-2">
                <LoaderCircle className="h-3.5 w-3.5 animate-spin" /> {detail.stage || t("videoStudio.processingHint")}
              </span>
              <span>{detail.progress}%</span>
            </div>
            <div className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-border">
              <div className="h-full bg-[var(--accent)] transition-all" style={{ width: `${detail.progress}%` }} />
            </div>
          </div>
        ) : null}
      </div>

      {preview ? (
        <div className="bg-black">
          <video className="mx-auto max-h-[420px] w-full" controls playsInline preload="metadata" src={preview}>
            <track kind="captions" />
          </video>
        </div>
      ) : null}

      <div className="flex flex-wrap gap-1 border-b border-border px-2 pt-2">
        {tabs.map(({ key, label, icon: Icon }) => (
          <button
            className={cn(
              "inline-flex min-h-10 items-center gap-2 rounded-t-[var(--radius-control)] border-b-2 px-3 text-xs font-medium transition-colors",
              tab === key
                ? "border-[var(--accent)] text-foreground"
                : "border-transparent text-foreground/60 hover:text-foreground",
            )}
            key={key}
            onClick={() => setTab(key)}
            type="button"
          >
            <Icon className="h-3.5 w-3.5" /> {label}
          </button>
        ))}
      </div>

      <div className="p-4 sm:p-5">
        {tab === "overview" ? (
          <OverviewTab detail={detail} onRenderShort={onRenderShort} renderingKey={renderingKey} />
        ) : null}
        {tab === "transcript" ? (
          <div className="space-y-3">
            <div className="flex justify-end">
              <button
                className="inline-flex min-h-9 items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 text-xs text-foreground/70 hover:bg-background"
                onClick={() => void onCopyTranscript()}
                type="button"
              >
                {t("videoStudio.copyTranscript")}
              </button>
            </div>
            {detail.segments && detail.segments.length > 0 ? (
              <div className="max-h-[460px] space-y-2 overflow-y-auto pr-1">
                {detail.segments.map((segment, index) => (
                  <div className="grid grid-cols-[64px_1fr] gap-3 text-sm" key={`${segment.start}-${index}`}>
                    <button
                      className="self-start rounded bg-background px-1.5 py-0.5 text-left font-mono text-[11px] text-foreground/60 hover:text-[var(--accent)]"
                      onClick={() => {
                        const video = document.querySelector("video");
                        if (video) {
                          video.currentTime = Math.max(0, segment.start);
                          void video.play();
                        }
                      }}
                      type="button"
                    >
                      {formatDuration(segment.start)}
                    </button>
                    <p className="text-foreground/85">{segment.text}</p>
                  </div>
                ))}
              </div>
            ) : (
              <p className="text-sm text-foreground/60">{t("videoStudio.noTranscript")}</p>
            )}
          </div>
        ) : null}
        {tab === "captions" ? <CaptionsTab detail={detail} /> : null}
      </div>
    </div>
  );
}

function OverviewTab({
  detail,
  onRenderShort,
  renderingKey,
}: {
  detail: VideoProject;
  onRenderShort: (short: VideoProjectShort, language: string) => Promise<void>;
  renderingKey: string | null;
}) {
  const t = useT();
  const labels = useShortsLabels();
  const analysis = detail.analysis;
  const options = detail.shorts_options;
  return (
    <div className="space-y-5">
      <section>
        <h3 className="text-sm font-semibold text-foreground">{t("videoStudio.summary")}</h3>
        <p className="mt-1.5 text-sm leading-6 text-foreground/80">
          {analysis.summary || t("videoStudio.noSummary")}
        </p>
        {analysis.hook ? (
          <p className="mt-3 rounded-[var(--radius-control)] border border-[var(--accent)]/40 bg-[color-mix(in_srgb,var(--accent)_8%,var(--bg))] p-3 text-sm italic text-foreground">
            “{analysis.hook}”
          </p>
        ) : null}
      </section>
      {analysis.tags.length > 0 ? (
        <section>
          <h3 className="text-sm font-semibold text-foreground">{t("videoStudio.tags")}</h3>
          <div className="mt-2 flex flex-wrap gap-1.5">
            {analysis.tags.map((tag) => (
              <span className="rounded-full border border-border px-2.5 py-1 text-xs text-foreground/70" key={tag}>
                #{tag}
              </span>
            ))}
          </div>
        </section>
      ) : null}
      <section className="flex flex-wrap gap-2">
        {detail.assets.subtitled_url ? (
          <a
            className="inline-flex min-h-10 items-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-xs font-medium text-white hover:bg-[var(--accent-hover)]"
            href={buildVideoProjectMediaUrl(detail.assets.subtitled_url, { download: true })}
          >
            <Download className="h-3.5 w-3.5" /> {t("videoStudio.downloadSubtitled")}
          </a>
        ) : null}
        {detail.assets.poster_url ? (
          <a
            className="inline-flex min-h-10 items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-xs font-medium text-foreground/80 hover:bg-background"
            href={buildVideoProjectMediaUrl(detail.assets.poster_url, { download: true })}
          >
            <Download className="h-3.5 w-3.5" /> {t("videoStudio.downloadPoster")}
          </a>
        ) : null}
      </section>
      {detail.shorts.length > 0 ? (
        <section>
          <div className="flex flex-wrap items-baseline justify-between gap-2">
            <h3 className="text-sm font-semibold text-foreground">{t("videoStudio.shorts")}</h3>
            {options ? (
              <span className="text-xs text-foreground/60">
                {t("videoStudio.shortsOptionsSummary", { length: labels.length(options.length), count: labels.count(options.count) })}
              </span>
            ) : null}
          </div>
          <div className="mt-2">
            <ShortsGrid detail={detail} onRenderShort={onRenderShort} renderingKey={renderingKey} />
          </div>
        </section>
      ) : null}
      {detail.assets.contact_sheet_url ? (
        <section>
          <h3 className="text-sm font-semibold text-foreground">{t("videoStudio.contactSheet")}</h3>
          <img
            alt={t("videoStudio.contactSheet")}
            className="mt-2 w-full rounded-[var(--radius-control)] border border-border"
            src={buildVideoProjectMediaUrl(detail.assets.contact_sheet_url)}
          />
        </section>
      ) : null}
    </div>
  );
}

function CaptionsTab({ detail }: { detail: VideoProject }) {
  const t = useT();
  if (detail.captions.length === 0) {
    return <p className="text-sm text-foreground/60">{t("videoStudio.captionsPending")}</p>;
  }
  return (
    <div className="space-y-2">
      <p className="text-sm text-foreground/70">{t("videoStudio.captionsHint")}</p>
      {detail.captions.map((caption) => (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-[var(--radius-control)] border border-border p-3" key={caption.language}>
          <div className="flex items-center gap-2">
            <span className="rounded bg-background px-2 py-1 font-mono text-[11px] uppercase text-foreground/70">{caption.language}</span>
            <span className="text-sm text-foreground">{caption.label}</span>
            {caption.is_source ? (
              <span className="rounded-full border border-[var(--accent)] px-2 py-0.5 text-[10px] uppercase text-[var(--accent)]">
                {t("videoStudio.sourceLanguage")}
              </span>
            ) : null}
          </div>
          <div className="flex gap-2">
            <a
              className="inline-flex min-h-9 items-center gap-1.5 rounded-[var(--radius-control)] border border-border px-2.5 text-xs text-foreground/80 hover:bg-background"
              href={buildVideoProjectMediaUrl(caption.srt_url, { download: true })}
            >
              <Download className="h-3.5 w-3.5" /> SRT
            </a>
            <a
              className="inline-flex min-h-9 items-center gap-1.5 rounded-[var(--radius-control)] border border-border px-2.5 text-xs text-foreground/80 hover:bg-background"
              href={buildVideoProjectMediaUrl(caption.vtt_url, { download: true })}
            >
              <Download className="h-3.5 w-3.5" /> VTT
            </a>
          </div>
        </div>
      ))}
      {detail.translation_errors && Object.keys(detail.translation_errors).length > 0 ? (
        <p className="mt-2 text-xs text-[var(--destructive)]">{t("videoStudio.translationWarning")}</p>
      ) : null}
    </div>
  );
}

function ShortsGrid({
  detail,
  onRenderShort,
  renderingKey,
}: {
  detail: VideoProject;
  onRenderShort: (short: VideoProjectShort, language: string) => Promise<void>;
  renderingKey: string | null;
}) {
  const t = useT();
  return (
    <div className="grid gap-4 sm:grid-cols-2">
      {detail.shorts.map((short) => (
        <article className="overflow-hidden rounded-[var(--radius)] border border-border" key={short.index}>
          <div className="relative bg-black">
            {short.video_url ? (
              <video
                className="aspect-[9/16] max-h-[360px] w-full object-contain"
                controls
                playsInline
                poster={short.poster_url ? buildVideoProjectMediaUrl(short.poster_url) : undefined}
                preload="metadata"
                src={buildVideoProjectMediaUrl(short.video_url)}
              />
            ) : short.poster_url ? (
                  <img alt="" className="aspect-[9/16] max-h-[360px] w-full object-cover" src={buildVideoProjectMediaUrl(short.poster_url)} />
            ) : (
              <div className="flex aspect-[9/16] max-h-[360px] items-center justify-center text-white/40">
                <Play className="h-8 w-8" />
              </div>
            )}
            <span className="absolute left-2 top-2 rounded bg-black/70 px-2 py-0.5 text-[11px] text-white">
              {t("videoStudio.shortNumber", { number: short.index + 1 })}
            </span>
          </div>
          <div className="space-y-2 p-3">
            <h3 className="text-sm font-semibold leading-5 text-foreground">{short.title || t("videoStudio.untitledShort")}</h3>
            {short.overlay_title ? (
              <p className="flex items-start gap-1.5 text-xs text-foreground/80">
                <Type aria-hidden="true" className="mt-0.5 h-3.5 w-3.5 shrink-0 text-[var(--accent)]" />
                <span>
                  <span className="sr-only">{t("videoStudio.overlayTitle")}: </span>
                  <span className="font-semibold uppercase tracking-wide" title={t("videoStudio.overlayTitle")}>
                    {short.overlay_title}
                  </span>
                </span>
              </p>
            ) : null}
            {short.hook ? <p className="text-xs italic text-foreground/70">“{short.hook}”</p> : null}
            {short.reason ? <p className="text-xs text-foreground/60">{short.reason}</p> : null}
            <p className="text-[11px] text-foreground/50">
              {formatDuration(short.start)} – {formatDuration(short.end)} · {formatDuration(short.duration)}
            </p>
            <div className="flex flex-wrap gap-1.5">
              {short.video_url ? (
                <a
                  className="inline-flex min-h-9 items-center gap-1.5 rounded-[var(--radius-control)] bg-[var(--accent)] px-2.5 text-xs font-medium text-white hover:bg-[var(--accent-hover)]"
                  href={buildVideoProjectMediaUrl(short.video_url, { download: true })}
                >
                  <Download className="h-3.5 w-3.5" /> MP4
                </a>
              ) : null}
              {detail.captions.map((caption) => {
                const rendered = short.renders.find((render) => render.language === caption.language);
                const key = `${short.index}:${caption.language}`;
                if (rendered) {
                  return (
                    <a
                      className="inline-flex min-h-9 items-center gap-1.5 rounded-[var(--radius-control)] border border-border px-2.5 text-xs text-foreground/80 hover:bg-background"
                      href={buildVideoProjectMediaUrl(rendered.url, { download: true })}
                      key={caption.language}
                    >
                      <Download className="h-3.5 w-3.5" /> {caption.language.toUpperCase()}
                    </a>
                  );
                }
                return (
                  <button
                    className="inline-flex min-h-9 items-center gap-1.5 rounded-[var(--radius-control)] border border-border px-2.5 text-xs text-foreground/70 hover:bg-background disabled:opacity-50"
                    disabled={renderingKey !== null}
                    key={caption.language}
                    onClick={() => void onRenderShort(short, caption.language)}
                    type="button"
                  >
                    {renderingKey === key ? <LoaderCircle className="h-3.5 w-3.5 animate-spin" /> : <Captions className="h-3.5 w-3.5" />}
                    {caption.language.toUpperCase()}
                  </button>
                );
              })}
            </div>
          </div>
        </article>
      ))}
    </div>
  );
}

export function VideoStudioEmptyState() {
  return (
    <div className="flex items-center gap-2 text-sm text-foreground/60">
      <X className="h-4 w-4" /> Video Studio is not available.
    </div>
  );
}
