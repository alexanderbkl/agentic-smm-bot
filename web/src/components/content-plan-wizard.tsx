"use client";

import Link from "next/link";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  CalendarDays,
  Check,
  CircleDashed,
  Clock,
  LoaderCircle,
  RefreshCcw,
  Save,
  Sparkles,
  Trash2,
  Upload,
} from "lucide-react";
import { ConfirmModal } from "@/components/confirm-modal";
import { EmptyState } from "@/components/empty-state";
import { CostEstimate, TextModelPicker, useImageEstimate, useMonthVideoEstimate, useTextModel } from "@/components/model-picker";
import { useClient } from "@/contexts/client-context";
import { useI18n } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { usePolling } from "@/hooks/use-polling";
import { notifyMeChanged } from "@/hooks/use-me";
import { apiFetch, ApiError } from "@/lib/api";
import { formatInTimeZone } from "@/lib/timezone";
import { cn } from "@/lib/utils";
import type { ContentPlan, ContentPlanMediaKind, ContentPlanSaveResponse, ContentPlanSlot, ContentPlansResponse } from "@/types/api";

const outlineButton =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background disabled:opacity-60";

const primaryButton =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60";

const smallButton =
  "inline-flex min-h-10 items-center justify-center gap-1.5 rounded-[var(--radius-control)] border border-border px-2.5 py-1.5 text-xs text-foreground transition-colors hover:bg-background disabled:opacity-60";

const fieldClass =
  "min-h-11 w-full rounded-[var(--radius-control)] border border-border bg-input px-3 py-2 text-base text-foreground outline-none transition-colors focus:border-[var(--accent)] sm:text-sm";

const DAY_OPTIONS = [7, 14, 30] as const;
const PER_DAY_OPTIONS = [1, 2, 3] as const;
const KIND_OPTIONS: ContentPlanMediaKind[] = ["text", "image", "video"];

function kindIcon(kind: ContentPlanMediaKind) {
  if (kind === "video") return "🎬";
  if (kind === "text") return "📝";
  return "🖼";
}

/** Web counterpart of the Telegram bot's /plan wizard. */
export function ContentPlanWizard() {
  const { activeClient } = useClient();
  const { notify } = useToast();
  const { t, timeZone, language } = useI18n();
  const zone = timeZone || "UTC";
  const textModel = useTextModel();
  const imageEstimateModel = useImageEstimate();
  const videoEstimateCost = useMonthVideoEstimate();
  const clientId = activeClient?.id;
  const [now, setNow] = useState(() => Date.now());

  const [plans, setPlans] = useState<ContentPlan[]>([]);
  const [plan, setPlan] = useState<ContentPlan | null>(null);
  const [isLoading, setIsLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [days, setDays] = useState<(typeof DAY_OPTIONS)[number]>(7);
  const [perDay, setPerDay] = useState<(typeof PER_DAY_OPTIONS)[number]>(1);
  const [kind, setKind] = useState<ContentPlanMediaKind>("image");
  const [theme, setTheme] = useState("");
  const [masterPlan, setMasterPlan] = useState("");
  const [isCreating, setIsCreating] = useState(false);

  const [isGenerating, setIsGenerating] = useState(false);
  const [isSaving, setIsSaving] = useState(false);
  const [withMedia, setWithMedia] = useState(true);
  const [saveResult, setSaveResult] = useState<{ saved: number; failed: number } | null>(null);

  const [editingSlot, setEditingSlot] = useState<number | null>(null);
  const [captionDraft, setCaptionDraft] = useState("");
  const [busySlot, setBusySlot] = useState<number | null>(null);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const uploadRefs = useRef(new Map<number, HTMLInputElement>());

  const loadPlans = useCallback(async () => {
    if (!clientId) {
      return;
    }
    const response = await apiFetch<ContentPlansResponse>("/content-plans");
    setPlans((response.plans ?? []).filter((entry) => entry.client_id === clientId));
  }, [clientId]);

  useEffect(() => {
    setPlan(null);
    setPlans([]);
    setSaveResult(null);
    if (!clientId) {
      return;
    }
    let active = true;
    const run = async () => {
      setIsLoading(true);
      try {
        await loadPlans();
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
  }, [clientId, loadPlans]);

  const refreshPlan = useCallback(async (id: string) => {
    const refreshed = await apiFetch<ContentPlan>(`/content-plans/${id}`);
    setPlan(refreshed);
  }, []);

  usePolling({
    enabled: Boolean(plan && (plan.busy || isGenerating || isSaving)),
    intervalMs: 3000,
    callback: async () => {
      if (!plan) {
        return;
      }
      await refreshPlan(plan.id).catch(() => undefined);
    },
  });

  const createPlan = async () => {
    if (!clientId) {
      return;
    }
    setIsCreating(true);
    setError(null);
    setSaveResult(null);
    try {
      const created = await apiFetch<ContentPlan>("/content-plans", {
        method: "POST",
        body: JSON.stringify({
          client_id: clientId,
          days,
          posts_per_day: perDay,
          kind,
          theme: theme.trim() || undefined,
          master_plan: masterPlan.trim() || undefined,
          language: activeClient?.language,
          model: textModel.provider || undefined,
        }),
      });
      setPlan(created);
      setEditingSlot(null);
      notify(t("plan.created"), "success");
      await loadPlans().catch(() => undefined);
    } catch (caughtError) {
      setError(caughtError instanceof ApiError ? caughtError.message : t("plan.createFailed"));
    } finally {
      setIsCreating(false);
    }
  };

  const openPlan = async (id: string) => {
    setError(null);
    setSaveResult(null);
    setEditingSlot(null);
    try {
      const loaded = await apiFetch<ContentPlan>(`/content-plans/${id}`);
      setPlan(loaded);
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("plan.loadFailed"), "error");
    }
  };

  const deletePlan = async () => {
    if (!plan) {
      return;
    }
    try {
      await apiFetch<void>(`/content-plans/${plan.id}`, { method: "DELETE" });
      setPlan(null);
      setDeleteOpen(false);
      await loadPlans().catch(() => undefined);
      notify(t("plan.deleted"), "success");
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("plan.deleteFailed"), "error");
    }
  };

  const generate = async (indexes: number[]) => {
    if (!plan) {
      return;
    }
    setIsGenerating(true);
    setError(null);
    try {
      const updated = await apiFetch<ContentPlan>(`/content-plans/${plan.id}/generate`, {
        method: "POST",
        body: JSON.stringify({ slot_indexes: indexes }),
      });
      setPlan(updated);
      notifyMeChanged();
      notify(t("plan.generateDone"), "success");
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("plan.generateFailed"), "error");
    } finally {
      setIsGenerating(false);
      setBusySlot(null);
    }
  };

  const generateRemaining = () => {
    if (!plan) {
      return;
    }
    const indexes = plan.slots.filter((slot) => !slot.generated).map((slot) => slot.index);
    if (indexes.length === 0) {
      notify(t("plan.allGenerated"), "info");
      return;
    }
    void generate(indexes);
  };

  const savePlan = async () => {
    if (!plan) {
      return;
    }
    setIsSaving(true);
    setError(null);
    setSaveResult(null);
    try {
      const response = await apiFetch<ContentPlanSaveResponse>(`/content-plans/${plan.id}/save`, {
        method: "POST",
        body: JSON.stringify({ with_media: withMedia }),
      });
      setPlan(response.plan);
      setSaveResult({ saved: response.saved, failed: response.failed });
      notifyMeChanged();
      if (response.saved > 0) {
        notify(t("plan.saveResult", { saved: response.saved, failed: response.failed }), response.failed > 0 ? "info" : "success", {
          actions: [{ label: t("plan.openPosts"), onClick: () => { window.location.href = "/gallery"; } }],
        });
      } else {
        notify(t("plan.saveNothing"), "info");
      }
      await loadPlans().catch(() => undefined);
    } catch (caughtError) {
      const message = caughtError instanceof ApiError ? caughtError.message : t("plan.saveFailed");
      setError(message.includes("publish") || message.includes("configured") ? t("plan.saveNotConfigured") : message);
    } finally {
      setIsSaving(false);
    }
  };

  const patchSlot = async (slot: ContentPlanSlot, patch: { caption?: string; kind?: ContentPlanMediaKind; keep?: boolean }) => {
    if (!plan) {
      return;
    }
    setBusySlot(slot.index);
    try {
      const updated = await apiFetch<ContentPlan>(`/content-plans/${plan.id}/slots/${slot.index}`, {
        method: "PATCH",
        body: JSON.stringify(patch),
      });
      setPlan(updated);
      setEditingSlot(null);
      setCaptionDraft("");
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("plan.slotUpdateFailed"), "error");
    } finally {
      setBusySlot(null);
    }
  };

  const uploadSlotMedia = async (slot: ContentPlanSlot, file: File) => {
    if (!plan) {
      return;
    }
    if (file.size > 50 * 1024 * 1024) {
      notify(t("plan.uploadTooBig"), "error");
      return;
    }
    setBusySlot(slot.index);
    try {
      const form = new FormData();
      form.append("file", file);
      const updated = await apiFetch<ContentPlan>(`/content-plans/${plan.id}/slots/${slot.index}/media`, {
        method: "POST",
        body: form,
      });
      setPlan(updated);
      notify(t("plan.uploadedOk"), "success");
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("plan.uploadFailed"), "error");
    } finally {
      setBusySlot(null);
    }
  };

  const counts = useMemo(() => {
    if (!plan) {
      return { generated: 0, kept: 0, saved: 0, total: 0 };
    }
    return plan.slots.reduce(
      (acc, slot) => ({
        generated: acc.generated + (slot.generated ? 1 : 0),
        kept: acc.kept + (slot.generated && slot.keep && !slot.post_draft_id ? 1 : 0),
        saved: acc.saved + (slot.post_draft_id ? 1 : 0),
        total: acc.total + 1,
      }),
      { generated: 0, kept: 0, saved: 0, total: 0 },
    );
  }, [plan]);

  const estimate = useMemo(() => {
    if (!plan) {
      return { textCost: 0, imageCost: 0, videoCost: 0, textGroups: 0, imageCount: 0, videoCount: 0 };
    }
    const ungenerated = plan.slots.filter((slot) => !slot.generated).length;
    const textGroups = Math.ceil(ungenerated / 3);
    let imageCount = 0;
    let videoCount = 0;
    for (const slot of plan.slots) {
      if (!slot.generated || !slot.keep || slot.post_draft_id || new Date(slot.scheduled_at).getTime() <= now) {
        continue;
      }
      if (slot.kind === "image" && !slot.uploaded_image) {
        imageCount += 1;
      }
      if (slot.kind === "video") {
        if (!slot.uploaded_image && !slot.uploaded_video) {
          imageCount += 1;
        }
        if (!slot.uploaded_video) {
          videoCount += 1;
        }
      }
    }
    return {
      textCost: (textModel.estimate ?? 0) * textGroups,
      imageCost: (imageEstimateModel.estimate ?? 0) * imageCount,
      videoCost: (videoEstimateCost ?? 0) * videoCount,
      textGroups,
      imageCount,
      videoCount,
    };
  }, [imageEstimateModel.estimate, now, plan, textModel.estimate, videoEstimateCost]);

  useEffect(() => {
    setNow(Date.now());
  }, [plan]);

  if (!activeClient) {
    return <EmptyState />;
  }

  if (plan) {
    const busy = plan.busy || isGenerating || isSaving;
    const saveEstimate = withMedia ? estimate.imageCost + estimate.videoCost : 0;
    return (
      <div className="mx-auto w-full max-w-5xl">
        <div className="mb-4 flex flex-wrap items-start justify-between gap-3 sm:mb-6">
          <div className="min-w-0">
            <h2 className="text-xl font-semibold text-foreground sm:text-2xl">{t("plan.title")}</h2>
            <p className="mt-1 text-sm text-foreground/65">
              {t("plan.overview", { name: activeClient.name, days: plan.days, perDay: plan.posts_per_day })}
            </p>
          </div>
          <div className="flex flex-wrap gap-2">
            <button
              className={outlineButton}
              disabled={busy}
              onClick={() => {
                setPlan(null);
                setSaveResult(null);
              }}
              type="button"
            >
              <Sparkles className="h-4 w-4" /> {t("plan.newPlan")}
            </button>
            <button
              className={`${outlineButton} !border-[var(--destructive)] text-[var(--destructive)]`}
              disabled={busy}
              onClick={() => setDeleteOpen(true)}
              type="button"
            >
              <Trash2 className="h-4 w-4" /> {t("plan.delete")}
            </button>
          </div>
        </div>

        <div className="rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
          <div className="flex flex-wrap items-center gap-2">
            <span className="rounded-full border border-[var(--accent)] px-2.5 py-1 text-[10px] uppercase tracking-wide text-[var(--accent)]">
              {plan.status === "saved" ? t("plan.statusSaved") : plan.busy ? t("plan.statusSaving") : t("plan.statusDraft")}
            </span>
            <span className="text-xs text-foreground/60">
              {t("plan.stats", { generated: counts.generated, total: counts.total, kept: counts.kept, saved: counts.saved })}
            </span>
            {plan.theme ? <span className="text-xs text-foreground/60">· {plan.theme}</span> : null}
          </div>
          {plan.master_plan ? (
            <p className="mt-2 line-clamp-2 text-xs text-foreground/60">{t("plan.masterPlanLabel")}: {plan.master_plan}</p>
          ) : null}

          <div className="mt-3 flex flex-wrap gap-2">
            <button className={primaryButton} disabled={busy} onClick={generateRemaining} type="button">
              {isGenerating || plan.busy ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Sparkles className="h-4 w-4" />}
              {isGenerating || plan.busy ? t("plan.generating") : t("plan.generateRemaining")}
            </button>
            <button className={outlineButton} disabled={busy} onClick={() => void loadPlans()} type="button">
              <RefreshCcw className="h-4 w-4" /> {t("plan.refresh")}
            </button>
          </div>

          <p className="mt-3 rounded-[var(--radius-control)] border border-dashed border-border px-3 py-2 text-xs text-foreground/60">
            {t("plan.memoryNote")}
          </p>
        </div>

        {error !== null ? (
          <div className="mt-4 rounded-[var(--radius)] border border-[var(--destructive)] px-4 py-3 text-sm text-[var(--destructive)]">{error}</div>
        ) : null}
        {saveResult ? (
          <div className="mt-4 rounded-[var(--radius)] border border-[var(--accent)] px-4 py-3 text-sm text-foreground">
            {t("plan.saveResult", { saved: saveResult.saved, failed: saveResult.failed })}
          </div>
        ) : null}

        <div className="mt-4 space-y-3">
          {plan.slots.map((slot) => {
            const saved = Boolean(slot.post_draft_id);
            const isEdit = editingSlot === slot.index;
            const slotBusy = busySlot === slot.index || busy;
            return (
              <div key={slot.index} className="rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div className="min-w-0">
                    <p className="flex flex-wrap items-center gap-2 text-sm font-medium text-foreground">
                      <Clock className="h-3.5 w-3.5 shrink-0 text-foreground/50" />
                      {formatInTimeZone(slot.scheduled_at, zone, language)}
                      <span className="text-xs font-normal text-foreground/55">
                        {t("plan.slotN", { n: slot.index + 1 })}
                      </span>
                    </p>
                    <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-foreground/60">
                      <span>{kindIcon(slot.kind)} {t(`plan.format.${slot.kind}`)}</span>
                      {slot.generated ? <span>· {t("plan.generated")}</span> : <span>· {t("plan.notGenerated")}</span>}
                      {slot.uploaded_media ? <span>· {t("plan.uploaded")}</span> : null}
                      {slot.keep && slot.generated && !saved ? <span>· {t("plan.kept")}</span> : null}
                      {saved ? <span className="text-[var(--accent)]">· {t("plan.savedAs", { id: slot.post_draft_id ?? 0 })}</span> : null}
                    </div>
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    {slot.cost_usd ? <span className="text-[11px] text-foreground/55">{t("plan.slotCost", { cost: `$${slot.cost_usd.toFixed(3)}` })}</span> : null}
                    {slot.generated && !saved ? (
                      <button
                        aria-pressed={slot.keep}
                        className={slot.keep ? smallButton : `${smallButton} text-foreground/60`}
                        disabled={slotBusy}
                        onClick={() => void patchSlot(slot, { keep: !slot.keep })}
                        type="button"
                      >
                        {slot.keep ? <Check className="h-3.5 w-3.5 text-[var(--accent)]" /> : <CircleDashed className="h-3.5 w-3.5" />}
                        {slot.keep ? t("plan.keepOn") : t("plan.keepOff")}
                      </button>
                    ) : null}
                  </div>
                </div>

                <div className="mt-3 flex flex-wrap items-center gap-2">
                  <label className="text-[11px] uppercase tracking-wide text-foreground/55">
                    {t("plan.formatLabel")}
                    <select
                      className="ml-2 min-h-10 rounded-[var(--radius-control)] border border-border bg-input px-2 text-xs normal-case tracking-normal text-foreground"
                      disabled={slotBusy || saved}
                      onChange={(event) => void patchSlot(slot, { kind: event.target.value as ContentPlanMediaKind })}
                      value={slot.kind}
                    >
                      {KIND_OPTIONS.map((option) => (
                        <option key={option} value={option}>
                          {kindIcon(option)} {t(`plan.format.${option}`)}
                        </option>
                      ))}
                    </select>
                  </label>
                </div>

                {isEdit ? (
                  <div className="mt-3 rounded-[var(--radius-control)] border border-border bg-background p-3">
                    <label className="block text-xs uppercase tracking-wide text-foreground/60" htmlFor={`plan-caption-${slot.index}`}>
                      {t("plan.captionLabel")}
                      <textarea
                        className={`${fieldClass} mt-1.5 normal-case tracking-normal`}
                        id={`plan-caption-${slot.index}`}
                        onChange={(event) => setCaptionDraft(event.target.value)}
                        rows={5}
                        value={captionDraft}
                      />
                    </label>
                    <div className="mt-3 flex flex-wrap gap-2">
                      <button
                        className={primaryButton}
                        disabled={slotBusy || !captionDraft.trim()}
                        onClick={() => void patchSlot(slot, { caption: captionDraft })}
                        type="button"
                      >
                        <Save className="h-4 w-4" /> {t("plan.saveCaption")}
                      </button>
                      <button
                        className={outlineButton}
                        onClick={() => {
                          setEditingSlot(null);
                          setCaptionDraft("");
                        }}
                        type="button"
                      >
                        {t("common.cancel")}
                      </button>
                    </div>
                  </div>
                ) : slot.generated ? (
                  <div className="mt-3 space-y-2">
                    <p className="whitespace-pre-wrap break-words text-sm leading-6 text-foreground">{slot.caption}</p>
                    {slot.hashtags.length > 0 ? (
                      <p className="text-xs text-foreground/60">{slot.hashtags.map((tag) => (tag.startsWith("#") ? tag : `#${tag}`)).join(" ")}</p>
                    ) : null}
                    {slot.image_prompt ? (
                      <p className="rounded-[var(--radius-control)] border border-border bg-background px-3 py-2 text-xs text-foreground/60">
                        <span className="uppercase tracking-wide">{t("plan.imagePrompt")}: </span>
                        {slot.image_prompt}
                      </p>
                    ) : null}
                  </div>
                ) : (
                  <p className="mt-3 text-sm text-foreground/55">{t("plan.notGeneratedHint")}</p>
                )}

                {slot.error ? <p className="mt-2 text-xs text-[var(--destructive)]">{slot.error}</p> : null}

                {!saved ? (
                  <div className="mt-3 flex flex-wrap gap-2">
                    <button
                      className={smallButton}
                      disabled={slotBusy}
                      onClick={() => void generate([slot.index])}
                      type="button"
                    >
                      {slotBusy ? <LoaderCircle className="h-3.5 w-3.5 animate-spin" /> : <Sparkles className="h-3.5 w-3.5" />}
                      {slot.generated ? t("plan.regenerate") : t("plan.generate")}
                    </button>
                    <button
                      className={smallButton}
                      disabled={slotBusy}
                      onClick={() => {
                        setEditingSlot(slot.index);
                        setCaptionDraft(slot.caption);
                      }}
                      type="button"
                    >
                      {t("plan.editCaption")}
                    </button>
                    <input
                      ref={(node) => {
                        if (node) {
                          uploadRefs.current.set(slot.index, node);
                        } else {
                          uploadRefs.current.delete(slot.index);
                        }
                      }}
                      accept="image/png,image/jpeg,image/webp,image/gif,video/mp4,video/webm"
                      aria-label={t("plan.uploadMedia")}
                      className="sr-only"
                      onChange={(event) => {
                        const file = event.target.files?.[0];
                        event.target.value = "";
                        if (file) {
                          void uploadSlotMedia(slot, file);
                        }
                      }}
                      tabIndex={-1}
                      type="file"
                    />
                    <button
                      className={smallButton}
                      disabled={slotBusy}
                      onClick={() => uploadRefs.current.get(slot.index)?.click()}
                      type="button"
                    >
                      {slotBusy ? <LoaderCircle className="h-3.5 w-3.5 animate-spin" /> : <Upload className="h-3.5 w-3.5" />}
                      {t("plan.uploadMedia")}
                    </button>
                  </div>
                ) : (
                  <Link className={`${smallButton} mt-3 w-fit`} href="/gallery">
                    {t("plan.openPosts")}
                  </Link>
                )}
              </div>
            );
          })}
        </div>

        <div className="mt-4 rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
          <h3 className="text-base font-semibold text-foreground">{t("plan.savePlan")}</h3>
          <p className="mt-1 text-sm text-foreground/65">{t("plan.saveHint", { zone })}</p>
          <label className="mt-3 flex min-h-11 cursor-pointer items-center gap-2 text-sm text-foreground">
            <input
              checked={withMedia}
              className="accent-[var(--accent)]"
              disabled={busy}
              onChange={(event) => setWithMedia(event.target.checked)}
              type="checkbox"
            />
            {t("plan.withMedia")}
          </label>
          <p className="mt-1 text-xs text-foreground/55">{t("plan.withMediaHint")}</p>
          {withMedia ? (
            <div className="mt-2 space-y-1 text-sm text-foreground">
              <p>{t("plan.estimateImage", { count: estimate.imageCount, cost: `$${estimate.imageCost.toFixed(3)}` })}</p>
              <p>{t("plan.estimateVideo", { count: estimate.videoCount, cost: `$${estimate.videoCost.toFixed(3)}` })}</p>
              <p className="text-xs text-foreground/55">{t("plan.estimateMedia", { cost: `$${saveEstimate.toFixed(3)}` })}</p>
            </div>
          ) : null}
          <button className={`${primaryButton} mt-4`} disabled={busy} onClick={() => void savePlan()} type="button">
            {isSaving || plan.busy ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Save className="h-4 w-4" />}
            {isSaving || plan.busy ? t("plan.saving") : t("plan.save")}
          </button>
        </div>

        <ConfirmModal
          cancelLabel={t("common.cancel")}
          confirmLabel={t("plan.delete")}
          description={t("plan.deleteDescription")}
          isBusy={false}
          onCancel={() => setDeleteOpen(false)}
          onConfirm={() => void deletePlan()}
          open={deleteOpen}
          title={t("plan.deleteTitle")}
        />
      </div>
    );
  }

  return (
    <div className="mx-auto w-full max-w-4xl">
      <div className="mb-4 sm:mb-6">
        <h2 className="text-xl font-semibold text-foreground sm:text-2xl">{t("plan.title")}</h2>
        <p className="mt-1 text-sm text-foreground/65">{t("plan.subtitle", { name: activeClient.name })}</p>
      </div>

      {error !== null ? (
        <div className="mb-4 rounded-[var(--radius)] border border-[var(--destructive)] px-4 py-3 text-sm text-[var(--destructive)]">{error}</div>
      ) : null}

      <div className="rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-5">
        <h3 className="flex items-center gap-2 text-base font-semibold text-foreground">
          <CalendarDays className="h-4 w-4 text-[var(--accent)]" /> {t("plan.configureTitle")}
        </h3>
        <p className="mt-1 text-sm text-foreground/65">{t("plan.configureHint", { zone })}</p>

        <fieldset className="mt-4">
          <legend className="mb-1.5 text-xs uppercase tracking-wide text-foreground/60">{t("plan.days")}</legend>
          <div className="flex flex-wrap gap-2">
            {DAY_OPTIONS.map((option) => (
              <label
                key={option}
                className={cn(
                  "flex min-h-11 cursor-pointer items-center gap-2 rounded-[var(--radius-control)] border px-3 py-2 text-sm",
                  days === option ? "border-[var(--accent)] bg-background" : "border-border hover:bg-background",
                )}
              >
                <input checked={days === option} className="accent-[var(--accent)]" name="plan-days" onChange={() => setDays(option)} type="radio" />
                {t("plan.daysOption", { count: option })}
              </label>
            ))}
          </div>
        </fieldset>

        <fieldset className="mt-4">
          <legend className="mb-1.5 text-xs uppercase tracking-wide text-foreground/60">{t("plan.postsPerDay")}</legend>
          <div className="flex flex-wrap gap-2">
            {PER_DAY_OPTIONS.map((option) => (
              <label
                key={option}
                className={cn(
                  "flex min-h-11 cursor-pointer items-center gap-2 rounded-[var(--radius-control)] border px-3 py-2 text-sm",
                  perDay === option ? "border-[var(--accent)] bg-background" : "border-border hover:bg-background",
                )}
              >
                <input checked={perDay === option} className="accent-[var(--accent)]" name="plan-perday" onChange={() => setPerDay(option)} type="radio" />
                {t("plan.postsOption", { count: option })}
              </label>
            ))}
          </div>
        </fieldset>

        <fieldset className="mt-4">
          <legend className="mb-1.5 text-xs uppercase tracking-wide text-foreground/60">{t("plan.format")}</legend>
          <div className="flex flex-wrap gap-2">
            {KIND_OPTIONS.map((option) => (
              <label
                key={option}
                className={cn(
                  "flex min-h-11 cursor-pointer items-center gap-2 rounded-[var(--radius-control)] border px-3 py-2 text-sm",
                  kind === option ? "border-[var(--accent)] bg-background" : "border-border hover:bg-background",
                )}
              >
                <input checked={kind === option} className="accent-[var(--accent)]" name="plan-kind" onChange={() => setKind(option)} type="radio" />
                {kindIcon(option)} {t(`plan.format.${option}`)}
              </label>
            ))}
          </div>
        </fieldset>

        <label className="mt-4 block text-xs uppercase tracking-wide text-foreground/60" htmlFor="plan-theme">
          {t("plan.theme")}
          <input
            className={`${fieldClass} mt-1.5 normal-case tracking-normal`}
            id="plan-theme"
            onChange={(event) => setTheme(event.target.value)}
            placeholder={t("plan.themePlaceholder")}
            value={theme}
          />
        </label>
        <label className="mt-3 block text-xs uppercase tracking-wide text-foreground/60" htmlFor="plan-master">
          {t("plan.masterPlan")}
          <textarea
            className={`${fieldClass} mt-1.5 normal-case tracking-normal`}
            id="plan-master"
            onChange={(event) => setMasterPlan(event.target.value)}
            placeholder={t("plan.masterPlanPlaceholder")}
            rows={3}
            value={masterPlan}
          />
        </label>

        <div className="mt-4">
          <TextModelPicker disabled={isCreating} models={textModel.models} onChange={textModel.setProvider} provider={textModel.provider} />
        </div>
        <div className="mt-3 flex flex-wrap items-center gap-3">
          <CostEstimate compact cost={(textModel.estimate ?? 0) * Math.ceil((days * perDay) / 3)} />
          <span className="text-xs text-foreground/55">{t("plan.textEstimateHint", { count: Math.ceil((days * perDay) / 3) })}</span>
        </div>

        <button className={`${primaryButton} mt-4`} disabled={isCreating} onClick={() => void createPlan()} type="button">
          {isCreating ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <CalendarDays className="h-4 w-4" />}
          {isCreating ? t("plan.creating") : t("plan.create")}
        </button>
      </div>

      <section aria-labelledby="plan-recent-heading" className="mt-6">
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-base font-semibold text-foreground" id="plan-recent-heading">{t("plan.recentPlans")}</h3>
          <button className={smallButton} disabled={isLoading} onClick={() => void loadPlans()} type="button">
            {isLoading ? <LoaderCircle className="h-3.5 w-3.5 animate-spin" /> : <RefreshCcw className="h-3.5 w-3.5" />}
            {t("plan.refresh")}
          </button>
        </div>
        {plans.length === 0 ? (
          <p className="mt-2 rounded-[var(--radius)] border border-dashed border-border bg-sidebar px-4 py-6 text-center text-sm text-foreground/60">
            {t("plan.noPlans")}
          </p>
        ) : (
          <div className="mt-2 space-y-2">
            {plans.map((entry) => (
              <div key={entry.id} className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--radius)] border border-border bg-sidebar p-3">
                <div className="min-w-0">
                  <p className="text-sm font-medium text-foreground">
                    {t("plan.recentSummary", { days: entry.days, perDay: entry.posts_per_day })}
                  </p>
                  <p className="mt-0.5 text-xs text-foreground/60">
                    {entry.theme ? `${entry.theme} · ` : ""}
                    {entry.status === "saved" ? t("plan.statusSaved") : t("plan.statusDraft")} · {entry.slots.length} {t("plan.slots")}
                  </p>
                </div>
                <button className={outlineButton} onClick={() => void openPlan(entry.id)} type="button">
                  {t("plan.open")}
                </button>
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  );
}
